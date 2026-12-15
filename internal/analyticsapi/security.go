package analyticsapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Options configures the public request budget and operational endpoint access.
type Options struct {
	OperationalToken  string
	RequestsPerMinute int
	Burst             int
}

type clientBudget struct {
	tokens  float64
	updated time.Time
}

type requestLimiter struct {
	mu      sync.Mutex
	clients map[string]clientBudget
	rate    float64
	burst   float64
	now     func() time.Time
}

func newRequestLimiter(options Options) *requestLimiter {
	rate, burst := options.RequestsPerMinute, options.Burst
	if rate <= 0 {
		rate = 120
	}
	if burst <= 0 {
		burst = 60
	}
	return &requestLimiter{clients: make(map[string]clientBudget), rate: float64(rate) / 60,
		burst: float64(burst), now: time.Now}
}

func (l *requestLimiter) allow(remote string) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	budget, exists := l.clients[host]
	if !exists {
		// Bound memory even when clients rotate addresses.
		if len(l.clients) >= 4096 {
			idle := time.Duration(l.burst / l.rate * float64(time.Second))
			for key, entry := range l.clients {
				if now.Sub(entry.updated) >= idle {
					delete(l.clients, key)
				}
			}
			if len(l.clients) >= 4096 {
				return false
			}
		}
		budget = clientBudget{tokens: l.burst, updated: now}
	}
	elapsed := now.Sub(budget.updated).Seconds()
	if elapsed > 0 {
		budget.tokens = min(l.burst, budget.tokens+elapsed*l.rate)
		budget.updated = now
	}
	allowed := budget.tokens >= 1
	if allowed {
		budget.tokens--
	}
	l.clients[host] = budget
	return allowed
}

func secureHandler(next http.Handler, options Options) http.Handler {
	limiter := newRequestLimiter(options)
	tokenHash := sha256.Sum256([]byte(options.OperationalToken))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeError(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "Only GET and HEAD requests are supported.")
			return
		}
		if r.URL.Path != "/health" && !limiter.allow(r.RemoteAddr) {
			w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(1/limiter.rate)))))
			writeError(w, r, http.StatusTooManyRequests, "rate_limited", "Request budget exceeded.")
			return
		}
		if r.URL.Path == "/api/v1/pipeline/status" {
			if options.OperationalToken == "" {
				writeError(w, r, http.StatusServiceUnavailable, "operational_auth_unconfigured", "Operational access is not configured.")
				return
			}
			scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
			supplied := sha256.Sum256([]byte(token))
			if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" || subtle.ConstantTimeCompare(supplied[:], tokenHash[:]) != 1 {
				w.Header().Set("WWW-Authenticate", "Bearer")
				writeError(w, r, http.StatusUnauthorized, "unauthorized", "A valid bearer token is required.")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
