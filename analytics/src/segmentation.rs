//! Online Page-Hinkley and retrospective penalized change-point segmentation.
use serde::Serialize;

#[derive(Debug, Clone, Serialize)]
pub struct OnlineShift {
    pub index: usize,
    pub direction: &'static str,
    pub baseline: f64,
    pub current: f64,
    pub statistic: f64,
    pub prior_points: usize,
}

/// Incremental, two-sided Page-Hinkley detector with a running mean.
pub struct PageHinkley {
    minimum: usize,
    drift: f64,
    threshold: f64,
    index: usize,
    count: usize,
    mean: f64,
    positive: f64,
    negative: f64,
}

impl PageHinkley {
    pub fn new(minimum: usize, drift: f64, threshold: f64) -> Result<Self, &'static str> {
        if minimum == 0
            || !drift.is_finite()
            || drift < 0.0
            || !threshold.is_finite()
            || threshold <= 0.0
        {
            return Err("invalid Page-Hinkley configuration");
        }
        Ok(Self {
            minimum,
            drift,
            threshold,
            index: 0,
            count: 0,
            mean: 0.0,
            positive: 0.0,
            negative: 0.0,
        })
    }

    /// Clear the running statistics after a gap. The input index remains monotonic.
    pub fn reset(&mut self) {
        self.count = 0;
        self.mean = 0.0;
        self.positive = 0.0;
        self.negative = 0.0;
    }

    /// Consume one observation. A non-finite value marks a gap and resets state.
    pub fn update(&mut self, value: f64) -> Option<OnlineShift> {
        let index = self.index;
        self.index += 1;
        if !value.is_finite() {
            self.reset();
            return None;
        }
        if self.count >= self.minimum {
            self.positive = (self.positive + value - self.mean - self.drift).max(0.0);
            self.negative = (self.negative + value - self.mean + self.drift).min(0.0);
            if self.positive.max(-self.negative) >= self.threshold {
                let shift = OnlineShift {
                    index,
                    direction: if self.positive >= -self.negative {
                        "increase"
                    } else {
                        "decrease"
                    },
                    baseline: self.mean,
                    current: value,
                    statistic: self.positive.max(-self.negative),
                    prior_points: self.count,
                };
                self.reset();
                self.count = 1;
                self.mean = value;
                return Some(shift);
            }
        }
        self.count += 1;
        self.mean += (value - self.mean) / self.count as f64;
        None
    }
}

/// Run the incremental detector over a slice.
pub fn page_hinkley(
    values: &[f64],
    minimum: usize,
    drift: f64,
    threshold: f64,
) -> Vec<OnlineShift> {
    let Ok(mut detector) = PageHinkley::new(minimum, drift, threshold) else {
        return Vec::new();
    };
    values
        .iter()
        .filter_map(|&value| detector.update(value))
        .collect()
}

#[derive(Debug, Clone, Serialize)]
pub struct SegmentShift {
    pub index: usize,
    pub before_start: usize,
    pub after_end: usize,
    pub before_mean: f64,
    pub after_mean: f64,
    pub shift: f64,
}

/// PELT with squared-error cost and a per-change penalty. Segment lengths are
/// at least `minimum`. Pruning is delayed until the replacement is admissible.
pub fn pelt(values: &[f64], minimum: usize, penalty: f64) -> Vec<SegmentShift> {
    let n = values.len();
    if minimum == 0
        || n < minimum.saturating_mul(2)
        || !penalty.is_finite()
        || penalty <= 0.0
        || values.iter().any(|v| !v.is_finite())
    {
        return Vec::new();
    }
    // Center before accumulating to reduce cancellation in the squared-error cost.
    let origin = values[0];
    let mut sums = vec![0.0; n + 1];
    let mut squares = vec![0.0; n + 1];
    for (i, &value) in values.iter().enumerate() {
        let x = value - origin;
        sums[i + 1] = sums[i] + x;
        squares[i + 1] = squares[i] + x * x;
    }
    let cost = |a: usize, b: usize| {
        let sum = sums[b] - sums[a];
        (squares[b] - squares[a] - sum * sum / (b - a) as f64).max(0.0)
    };
    let mean = |a: usize, b: usize| origin + (sums[b] - sums[a]) / (b - a) as f64;
    let mut best = vec![f64::INFINITY; n + 1];
    let mut previous = vec![0; n + 1];
    best[0] = -penalty;
    let mut candidates = vec![(0usize, usize::MAX)];
    for end in minimum..=n {
        candidates.retain(|&(_, expires)| expires > end);
        let new = end - minimum;
        if new >= minimum && best[new].is_finite() {
            candidates.push((new, usize::MAX));
        }
        for &(start, _) in &candidates {
            let score = best[start] + cost(start, end) + penalty;
            if score < best[end] {
                best[end] = score;
                previous[end] = start;
            }
        }
        for (start, expires) in &mut candidates {
            if best[*start] + cost(*start, end) >= best[end] {
                *expires = (*expires).min(end.saturating_add(minimum));
            }
        }
    }
    if !best[n].is_finite() {
        return Vec::new();
    }
    let mut boundaries = vec![n];
    let mut end = n;
    while end > 0 {
        end = previous[end];
        boundaries.push(end);
    }
    boundaries.reverse();
    boundaries
        .windows(3)
        .map(|w| {
            let before = mean(w[0], w[1]);
            let after = mean(w[1], w[2]);
            SegmentShift {
                index: w[1],
                before_start: w[0],
                after_end: w[2],
                before_mean: before,
                after_mean: after,
                shift: after - before,
            }
        })
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn online_uses_only_past_and_resets_after_alarm_or_gap() {
        let values = [10., 10., 10., 30., 30., 30., f64::NAN, 50., 50., 50., 10.];
        let shifts = page_hinkley(&values, 3, 1., 15.);
        assert_eq!(shifts.iter().map(|s| s.index).collect::<Vec<_>>(), [3, 10]);
        assert_eq!(shifts[1].direction, "decrease");
        let mut streaming = PageHinkley::new(3, 1., 15.).unwrap();
        let incremental: Vec<_> = values
            .iter()
            .filter_map(|&v| streaming.update(v))
            .map(|s| s.index)
            .collect();
        assert_eq!(
            incremental,
            shifts.iter().map(|s| s.index).collect::<Vec<_>>()
        );
        assert!(PageHinkley::new(0, 1., 15.).is_err());
    }
    #[test]
    fn pelt_finds_sustained_segments_and_ignores_short_spikes() {
        let values = [
            10., 10., 10., 10., 10., 30., 30., 30., 30., 30., 10., 10., 10., 10., 10.,
        ];
        let shifts = pelt(&values, 3, 40.);
        assert_eq!(shifts.iter().map(|s| s.index).collect::<Vec<_>>(), [5, 10]);
        assert_eq!(shifts[0].shift, 20.);
        assert!(pelt(&[10., 10., 10., 30., 10., 10., 10.], 3, 1000.).is_empty());
    }

    #[test]
    fn pruned_segmentation_matches_exhaustive_optimal_partition() {
        for mask in 0..1024 {
            let values: Vec<_> = (0..10)
                .map(|i| if mask & (1 << i) == 0 { 10.0 } else { 13.0 })
                .collect();
            for minimum in [2, 3] {
                for penalty in [1.0, 8.0, 30.0] {
                    let cost = |a: usize, b: usize| {
                        let mean = values[a..b].iter().sum::<f64>() / (b - a) as f64;
                        values[a..b].iter().map(|v| (v - mean).powi(2)).sum::<f64>()
                    };
                    let mut optimal = vec![f64::INFINITY; 11];
                    optimal[0] = -penalty;
                    for end in minimum..=10 {
                        for start in 0..=end - minimum {
                            optimal[end] =
                                optimal[end].min(optimal[start] + cost(start, end) + penalty);
                        }
                    }
                    let shifts = pelt(&values, minimum, penalty);
                    let mut boundaries = vec![0];
                    boundaries.extend(shifts.iter().map(|s| s.index));
                    boundaries.push(10);
                    let actual = boundaries.windows(2).map(|w| cost(w[0], w[1])).sum::<f64>()
                        + shifts.len() as f64 * penalty;
                    assert!(
                        (actual - optimal[10]).abs() < 1e-7,
                        "{mask} {minimum} {penalty}"
                    );
                }
            }
        }
    }
}
