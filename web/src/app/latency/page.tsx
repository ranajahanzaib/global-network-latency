import { io } from "next/cache";
import Link from "next/link";
import { Suspense } from "react";

type ProbeOption = { id: string; country: string };
type Options = {
  probes: ProbeOption[];
  target_countries: string[];
  targets: string[];
};
type Metric = "median" | "p90" | "minimum" | "hops";
type Point = {
  date_utc: string;
  median_rtt_ms: number;
  p90_rtt_ms: number | null;
  minimum_rtt_ms: number | null;
  average_hops: number | null;
  path_count: number;
  sample_count: number;
};
type Series = {
  probe_id: string;
  probe_country: string;
  target_country: string;
  metric: Metric;
  points: Point[];
  aggregation: string;
};
type SearchParams = Record<string, string | string[] | undefined>;

const metrics: { id: Metric; label: string; heading: string }[] = [
  { id: "median", label: "Median RTT", heading: "median RTT" },
  { id: "p90", label: "P90 RTT", heading: "P90 RTT" },
  { id: "minimum", label: "Minimum RTT", heading: "minimum RTT" },
  { id: "hops", label: "Average hops", heading: "average hops" },
];

function param(params: SearchParams, name: string) {
  const value = params[name];
  return Array.isArray(value) ? (value[0] ?? "") : (value ?? "");
}

async function fetchAPI<T>(endpoint: string): Promise<T | null> {
  const apiRoot = process.env.OBSERVATORY_API_URL?.replace(/\/+$/, "");
  if (!apiRoot) return null;
  const response = await fetch(`${apiRoot}/api/v1/${endpoint}`, {
    cache: "no-store",
  });
  if (!response.ok) return null;
  const body = (await response.json()) as { data: T };
  return body.data;
}

function metricValue(point: Point, metric: Metric): number | null {
  if (metric === "p90") return point.p90_rtt_ms;
  if (metric === "minimum") return point.minimum_rtt_ms;
  if (metric === "hops") return point.average_hops;
  return point.median_rtt_ms;
}

function formatDay(value: string) {
  return new Intl.DateTimeFormat("en", {
    month: "short",
    day: "numeric",
    timeZone: "UTC",
  }).format(new Date(`${value}T00:00:00Z`));
}

function LatencyChart({ points, metric }: { points: Point[]; metric: Metric }) {
  const values = points
    .map((point) => metricValue(point, metric))
    .filter(
      (value): value is number => value !== null && Number.isFinite(value),
    );
  if (!values.length)
    return (
      <div className="latency-empty">No observations match these filters.</div>
    );
  const width = 1000;
  const height = 300;
  const pad = { top: 20, right: 28, bottom: 42, left: 66 };
  const min = Math.min(0, ...values);
  const max = Math.max(...values);
  const range = Math.max(1, max - min);
  const chartWidth = width - pad.left - pad.right;
  const chartHeight = height - pad.top - pad.bottom;
  const coords = points.flatMap((point, index) => {
    const value = metricValue(point, metric);
    if (value === null || !Number.isFinite(value)) return [];
    return [
      {
        x:
          pad.left +
          (points.length < 2
            ? chartWidth / 2
            : (index * chartWidth) / (points.length - 1)),
        y: pad.top + chartHeight - ((value - min) / range) * chartHeight,
        value,
        point,
      },
    ];
  });
  const path = coords
    .map(
      ({ x, y }, index) =>
        `${index ? "L" : "M"}${x.toFixed(1)},${y.toFixed(1)}`,
    )
    .join(" ");
  const ticks = Array.from(
    { length: 5 },
    (_, index) => min + ((max - min) * index) / 4,
  );
  const unit = metric === "hops" ? "hops" : "ms";
  return (
    <div className="latency-chart-wrap">
      <svg
        className="latency-chart"
        viewBox={`0 0 ${width} ${height}`}
        role="img"
        aria-labelledby="latency-chart-title latency-chart-desc"
      >
        <title id="latency-chart-title">
          {metrics.find((item) => item.id === metric)?.label} by UTC day
        </title>
        <desc id="latency-chart-desc">
          {metrics.find((item) => item.id === metric)?.label} aggregated per UTC
          day over the selected probe&apos;s published destination path metrics.
          Exact observations are also listed in the table below.
        </desc>
        {ticks.map((tick, index) => {
          const y = pad.top + chartHeight - (index * chartHeight) / 4;
          return (
            <g key={index}>
              <line
                x1={pad.left}
                x2={width - pad.right}
                y1={y}
                y2={y}
                className="latency-gridline"
              />
              <text
                x={pad.left - 10}
                y={y + 4}
                textAnchor="end"
                className="latency-axis-label"
              >
                {tick.toFixed(metric === "hops" ? 0 : 1)}
              </text>
            </g>
          );
        })}
        <path d={path} className="latency-series-line" />
        {coords.map(({ x, y, value, point }) => (
          <circle
            key={point.date_utc}
            cx={x}
            cy={y}
            r="4"
            className="latency-series-point"
          >
            <title>{`${point.date_utc} · ${value.toFixed(2)} ${unit} · ${point.path_count} path rows · ${point.sample_count} samples`}</title>
          </circle>
        ))}
        {coords.length > 0 && (
          <>
            <text x={pad.left} y={height - 12} className="latency-axis-label">
              {formatDay(coords[0].point.date_utc)}
            </text>
            <text
              x={width - pad.right}
              y={height - 12}
              textAnchor="end"
              className="latency-axis-label"
            >
              {formatDay(coords[coords.length - 1].point.date_utc)}
            </text>
          </>
        )}
      </svg>
    </div>
  );
}

export default function LatencyPage({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  return (
    <Suspense
      fallback={
        <main className="shell">
          <div className="loading-state" role="status">
            Loading latency snapshot…
          </div>
        </main>
      }
    >
      <LatencyDashboard searchParams={searchParams} />
    </Suspense>
  );
}

async function LatencyDashboard({
  searchParams,
}: {
  searchParams: Promise<SearchParams>;
}) {
  await io();
  const params = await searchParams;
  const [options, apiRoot] = await Promise.all([
    fetchAPI<Options>("latency/options"),
    Promise.resolve(process.env.OBSERVATORY_API_URL?.replace(/\/+$/, "") ?? ""),
  ]);
  const selectedProbe =
    param(params, "probe_id") || options?.probes[0]?.id || "";
  const targetCountry = param(params, "target_country");
  const dateFrom = param(params, "date_from");
  const dateTo = param(params, "date_to");
  const requestedMetric = param(params, "metric");
  const metric: Metric = metrics.some((item) => item.id === requestedMetric)
    ? (requestedMetric as Metric)
    : "median";
  const query = new URLSearchParams({
    probe_id: selectedProbe,
    metric,
    limit: "1000",
  });
  if (targetCountry) query.set("target_country", targetCountry);
  if (dateFrom) query.set("date_from", dateFrom);
  if (dateTo) query.set("date_to", dateTo);
  const series = selectedProbe
    ? await fetchAPI<Series>(`latency?${query.toString()}`)
    : null;
  const selectedOption = options?.probes.find(
    (probe) => probe.id === selectedProbe,
  );
  const values =
    series?.points
      .map((point) => metricValue(point, metric))
      .filter(
        (value): value is number => value !== null && Number.isFinite(value),
      ) ?? [];
  const average = values.length
    ? values.reduce((sum, value) => sum + value, 0) / values.length
    : null;
  const unit = metric === "hops" ? "hops" : "ms";

  return (
    <main className="shell">
      <aside className="sidebar">
        <Link className="brand" href="/" aria-label="Pathwatch overview">
          <span className="brand-mark">⌁</span>
          <span>
            PATHWATCH<small>INTERNET OBSERVATORY</small>
          </span>
        </Link>
        <div className="nav-label">WORKSPACE</div>
        <nav aria-label="Main navigation">
          <Link className="nav-item" href="/" aria-label="Overview">
            <span className="nav-icon" aria-hidden="true">◈</span>Overview
          </Link>
          <Link
            className="nav-item selected"
            href="/latency"
            aria-label="Latency Explorer"
            aria-current="page"
          >
            <span className="nav-icon" aria-hidden="true">⌁</span>Latency Explorer
            <span className="nav-active" />
          </Link>
          <Link className="nav-item" href="/#data-status" aria-label="Data sources">
            <span className="nav-icon" aria-hidden="true">▤</span>Data sources
          </Link>
        </nav>
        <div className="sidebar-bottom">
          <div className="source-card">
            <div className="eyebrow">OBSERVATION STATUS</div>
            <div className="source-line">
              <span
                className={`status-dot ${series ? "connected" : "muted"}`}
              />
              {series ? "Historical snapshot loaded" : "No matching snapshot"}
            </div>
            <p>Daily GeoCables aggregates. Times are UTC.</p>
            <Link href="/#data-status">
              View data sources <span>↗</span>
            </Link>
          </div>
          <div className="sidebar-foot">
            RESEARCH WORKSPACE <span>v0.1 · DEVELOPMENT</span>
          </div>
        </div>
      </aside>
      <section className="main-area">
        <header className="topbar">
          <div className="breadcrumb">
            <Link href="/">Observatory</Link>
            <span>/</span>
            <b>Latency Explorer</b>
          </div>
          <div className="top-actions">
            <span className="utc">◷ &nbsp;TIMES DISPLAYED IN UTC</span>
            <div className="avatar" aria-label="Public workspace">
              PW
            </div>
          </div>
        </header>
        <div className="content">
          <div className="page-heading">
            <div>
              <div className="eyebrow kicker">HISTORICAL PATH PERFORMANCE</div>
              <h1>Latency Explorer</h1>
              <p className="subhead">
                Filter daily path aggregates by source measurement point,
                destination region, time, and metric.
              </p>
            </div>
            <span className="status">
              {series?.points.length ?? 0} observed days
            </span>
          </div>
          {!apiRoot && (
            <div className="notice" role="status">
              <span className="notice-icon">i</span>
              <div>
                <b>Start the local analytics API to explore latency</b>
                <p>
                  Run <code>make api</code> in one terminal and{" "}
                  <code>make dev-api</code> in another.
                </p>
              </div>
            </div>
          )}
          <form
            className="latency-filters"
            action="/latency"
            method="get"
            aria-label="Filter latency observations"
          >
            <label>
              Source measurement point
              <select name="probe_id" required defaultValue={selectedProbe}>
                {(options?.probes ?? []).map((probe) => (
                  <option key={probe.id} value={probe.id}>
                    {probe.id} · {probe.country}
                  </option>
                ))}
              </select>
            </label>
            <label>
              Destination country
              <select name="target_country" defaultValue={targetCountry}>
                <option value="">All destinations</option>
                {(options?.target_countries ?? []).map((country) => (
                  <option key={country} value={country}>
                    {country}
                  </option>
                ))}
              </select>
            </label>
            <label>
              Metric
              <select name="metric" defaultValue={metric}>
                {metrics.map((item) => (
                  <option key={item.id} value={item.id}>
                    {item.label}
                  </option>
                ))}
              </select>
            </label>
            <label>
              From date (UTC)
              <input type="date" name="date_from" defaultValue={dateFrom} />
            </label>
            <label>
              To date (UTC)
              <input type="date" name="date_to" defaultValue={dateTo} />
            </label>
            <button type="submit">Apply filters</button>
          </form>

          <section
            className="panel latency-panel"
            aria-labelledby="latency-series-heading"
          >
            <div className="panel-heading">
              <div>
                <h2 id="latency-series-heading">
                  Daily{" "}
                  {metrics.find((item) => item.id === metric)?.heading}{" "}
                  trend
                </h2>
                <p>
                  {selectedOption?.id ?? selectedProbe}
                  {selectedOption ? ` · ${selectedOption.country}` : ""} →{" "}
                  {targetCountry || "all destination countries"} ·{" "}
                  {series?.aggregation ?? "GeoCables daily snapshot"}
                </p>
              </div>
              <span className="state-pill">
                {values.length
                  ? `${values.length} DAILY VALUES`
                  : "NO OBSERVATIONS"}
              </span>
            </div>
            {series?.points.length ? (
              <LatencyChart points={series.points} metric={metric} />
            ) : (
              <div className="latency-empty">
                {apiRoot
                  ? "No observations match these filters, or the selected snapshot is unavailable."
                  : "Connect to the local analytics API to load filtered observations."}
              </div>
            )}
            <div className="latency-stats" aria-label="Filtered series summary">
              <div>
                <span>OBSERVED DAYS</span>
                <b>{series?.points.length ?? 0}</b>
              </div>
              <div>
                <span>MEAN OF DAILY VALUES</span>
                <b>
                  {average === null
                    ? "Unavailable"
                    : `${average.toFixed(2)} ${unit}`}
                </b>
              </div>
              <div>
                <span>DESTINATION SCOPE</span>
                <b>{targetCountry || "All countries"}</b>
              </div>
            </div>
            <div className="panel-foot">
              Each daily value is the median across the selected probe&apos;s
              published path-level daily statistics, including the reported
              average-hop values. P90 and minimum are medians of the
              corresponding published path-level statistics. These are not
              packet-level distributions, and the chart does not infer a
              physical route.
            </div>
          </section>

          <section
            className="panel anomaly-panel latency-table-panel"
            aria-labelledby="latency-table-heading"
          >
            <div className="panel-heading">
              <div>
                <h2 id="latency-table-heading">Daily observations</h2>
                <p>
                  Values returned by the active source, date, destination, and
                  metric filters
                </p>
              </div>
            </div>
            {series?.points.length ? (
              <div className="table-scroll">
                <table>
                  <caption className="sr-only">
                    Filtered daily GeoCables latency aggregates
                  </caption>
                  <thead>
                    <tr>
                      <th scope="col">DATE UTC</th>
                      <th scope="col">MEDIAN RTT</th>
                      <th scope="col">P90 RTT</th>
                      <th scope="col">MINIMUM RTT</th>
                      <th scope="col">AVG HOPS</th>
                      <th scope="col">PATH ROWS</th>
                      <th scope="col">SAMPLES</th>
                    </tr>
                  </thead>
                  <tbody>
                    {series.points.map((point) => (
                      <tr key={point.date_utc}>
                        <td>{formatDay(point.date_utc)}</td>
                        <td>{point.median_rtt_ms.toFixed(2)} ms</td>
                        <td>
                          {point.p90_rtt_ms === null
                            ? "Unavailable"
                            : `${point.p90_rtt_ms.toFixed(2)} ms`}
                        </td>
                        <td>
                          {point.minimum_rtt_ms === null
                            ? "Unavailable"
                            : `${point.minimum_rtt_ms.toFixed(2)} ms`}
                        </td>
                        <td>
                          {point.average_hops === null
                            ? "Unavailable"
                            : point.average_hops.toFixed(2)}
                        </td>
                        <td>{point.path_count}</td>
                        <td>{point.sample_count.toLocaleString("en")}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            ) : (
              <p className="empty-table">
                Daily observation rows appear when the selected filters match
                data in the local snapshot.
              </p>
            )}
          </section>
          <footer className="page-footer">
            <span>
              PATHWATCH <i>·</i> INTERNET PATH HEALTH OBSERVATORY
            </span>
            <span>
              Source measurements and derived aggregates are labeled separately.
            </span>
          </footer>
        </div>
      </section>
    </main>
  );
}
