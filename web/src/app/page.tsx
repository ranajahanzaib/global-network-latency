import { parseApiResponse } from "@observatory/contracts";
import worldMap from "@/data/world-countries-110m.json";
import { io } from "next/cache";
import Link from "next/link";
import { readdir, readFile } from "node:fs/promises";
import path from "node:path";
import { Suspense } from "react";

const sections = [
  { label: "Overview", href: "/", icon: "◈" },
  { label: "Latency Explorer", href: "/latency", icon: "⌁" },
  { label: "Data sources", href: "/#data-status", icon: "▤" },
];

type AnalysisReport = {
  anomalies: {
    observation_date_utc: string;
    probe_id: string;
    target: string;
    current_median_rtt_ms: number;
    baseline_median_rtt_ms: number;
    relative_increase: number | null;
    robust_z_score: number | null;
    historical_points: number;
    current_samples: number;
    classification: "transient" | "persistent";
  }[];
  summary: {
    observations_read: number;
    observations_with_median: number;
    observation_from_utc: string | null;
    observation_to_utc: string | null;
    paths_analyzed: number;
    anomalies: number;
    change_points?: number;
    persistent_incidents?: number;
    recovered_incidents?: number;
  };
  change_points?: {
    probe_id: string;
    target: string;
    target_country: string;
    detection_date_utc: string;
    direction: "increase" | "decrease";
    confirmation_start_utc: string;
    confirmation_end_utc: string;
    baseline_median_rtt_ms: number;
    confirmation_median_rtt_ms: number;
    absolute_shift_ms: number;
    relative_shift: number | null;
    cusum_statistic_ms: number;
    cusum_threshold_ms: number;
    detection_mode: "retrospective";
  }[];
  incidents?: {
    incident_id: string;
    probe_id: string;
    affected_probe_ids?: string[];
    state?: "suspected" | "detected" | "ongoing" | "improving" | "recovered" | "insufficient_data";
    target: string;
    target_country: string;
    candidate_start_utc: string;
    candidate_end_utc: string;
    candidate_days: number;
    baseline_median_rtt_ms: number;
    peak_median_rtt_ms: number;
    recovery_status:
      | "recovered_in_snapshot"
      | "no_recovery_evidence_in_snapshot";
    recovery_start_utc: string | null;
    recovery_end_utc: string | null;
    recovery_median_rtt_ms: number | null;
  }[];
};

type CoverageReport = {
  summary: { measurement_points: number };
  probe_country_coverage: {
    country_code: string;
    measurement_points: number;
    observations: number;
  }[];
};

type CrossSourceReport = {
  summary: {
    matched_country_days: number;
    matched_countries: string[];
    date_from_utc: string | null;
    date_to_utc: string | null;
  };
  comparison_scope: string;
  comparisons: {
    date_utc: string;
    probe_country: string;
    geocables: {
      median_of_path_daily_medians_ms: number;
      probe_count: number;
      path_count: number;
    };
    ripe_atlas: {
      median_of_probe_daily_medians_ms: number;
      probe_count: number;
      successful_rtt_samples: number;
      packet_loss_fraction: number | null;
    };
    ripe_minus_geocables_ms: number;
  }[];
};

type EvaluationReport = {
  evaluation_design: { eligible_path_series: number; limits: string[] };
  results: Record<
    "single_spike" | "persistent_step",
    Record<
      "static_threshold" | "rolling_median" | "mad" | "persistence",
      {
        synthetic_cases: number;
        detected_cases: number;
        recall_on_injected_cases: number | null;
        median_detection_delay_days: number | null;
      }
    >
  >;
};

type PathReport = {
  summary: {
    traces_read: number;
    paths_analyzed: number;
    unique_fingerprints: number;
    path_change_candidates: number;
  };
  path_changes: {
    path_id: string;
    probe_id: number;
    destination: string;
    before_timestamp_utc: string;
    after_timestamp_utc: string;
    before: { canonical: string; hop_count: number };
    after: { canonical: string; hop_count: number };
    similarity: {
      edit_similarity: number;
      sequence_similarity: number;
      hop_count_difference: number;
    };
    classification: string;
  }[];
};

type UpstreamRouteEvent = {
  detected_at_utc: string;
  event_type: string;
  severity: string;
  source_city: string;
  target_city: string;
  cable_name: string;
  rtt_current_ms: number | null;
  rtt_baseline_ms: number | null;
  ratio: number | null;
  description: string;
  cable_page: string;
  probe_country: string;
  probe_id: string;
};

type CountryFeature = {
  type: "Feature";
  properties: { name: string; countryCode: string };
  geometry: {
    type: "Polygon" | "MultiPolygon";
    coordinates: number[][][] | number[][][][];
  } | null;
};

const worldFeatures = (worldMap as unknown as { features: CountryFeature[] })
  .features;

function countryPath(feature: CountryFeature) {
  if (!feature.geometry) return "";
  const polygons =
    feature.geometry.type === "Polygon"
      ? [feature.geometry.coordinates as number[][][]]
      : (feature.geometry.coordinates as number[][][][]);
  return polygons
    .map((rings) =>
      rings
        .map(
          (ring) =>
            ring
              .map(([longitude, latitude], index) => {
                const x = ((longitude + 180) / 360) * 960;
                const y = ((90 - latitude) / 180) * 500;
                return `${index === 0 ? "M" : "L"}${x.toFixed(1)},${y.toFixed(1)}`;
              })
              .join(" ") + " Z",
        )
        .join(" "),
    )
    .join(" ");
}

function coverageColor(value: number, maximum: number) {
  const ratio = Math.sqrt(value / Math.max(1, maximum));
  const low = [19, 44, 43];
  const high = [86, 217, 192];
  return `rgb(${low.map((channel, index) => Math.round(channel + (high[index] - channel) * ratio)).join(",")})`;
}

function CountryCoverageMap({
  coverage,
}: {
  coverage: CoverageReport["probe_country_coverage"];
}) {
  const counts = new Map(
    coverage.map((item) => [
      item.country_code.toUpperCase(),
      item.measurement_points,
    ]),
  );
  const maximum = Math.max(1, ...counts.values());
  return (
    <section className="map-panel" aria-labelledby="map-title">
      <div className="map-panel-heading">
        <div>
          <h2 id="map-title">Geographic coverage</h2>
          <p>Observed measurement points by source country</p>
        </div>
        <span className="badge">COUNTRY LEVEL · NOT PROBE LOCATIONS</span>
      </div>
      <div className="map-canvas">
        <svg
          className="world-map"
          viewBox="0 0 960 500"
          role="img"
          aria-labelledby="world-map-title world-map-description"
        >
          <title id="world-map-title">
            World map of measurement point coverage
          </title>
          <desc id="world-map-description">
            Countries are shaded by the number of GeoCables measurement points.
            Shading represents country-level coverage and does not show
            individual probe locations.
          </desc>
          {worldFeatures.map((feature, index) => {
            const code = feature.properties.countryCode.toUpperCase();
            const points = counts.get(code) ?? 0;
            return (
              <path
                key={`${code}-${index}`}
                d={countryPath(feature)}
                fill={points ? coverageColor(points, maximum) : "#172129"}
                className={points ? "map-country has-coverage" : "map-country"}
                aria-label={
                  points
                    ? `${feature.properties.name}: ${points} measurement points`
                    : `${feature.properties.name}: no measurement points in this snapshot`
                }
              >
                <title>
                  {points
                    ? `${feature.properties.name} · ${points} measurement point${points === 1 ? "" : "s"}`
                    : `${feature.properties.name} · no measurement points in this snapshot`}
                </title>
              </path>
            );
          })}
        </svg>
        {!coverage.length && (
          <div className="map-empty-state">
            Country coverage appears here after a coverage report is generated.
          </div>
        )}
      </div>
      <div
        className="map-legend"
        aria-label={`Map shading shows measurement points per country, from 1 to ${maximum}; gray countries have no observation`}
      >
        <span>
          <i className="legend-swatch low" />1
        </span>
        <span className="legend-gradient" aria-hidden="true" />
        <span>{maximum} points</span>
        <span>
          <i className="legend-swatch none" />
          No observation
        </span>
        <span className="map-credit">Natural Earth · 1:110m boundaries</span>
      </div>
    </section>
  );
}

async function readLatest<T>(
  directory: string,
  pattern: RegExp,
): Promise<T | null> {
  try {
    const files = (await readdir(directory))
      .filter((file) => pattern.test(file))
      .sort()
      .reverse();
    if (!files.length) return null;
    return JSON.parse(
      await readFile(path.join(directory, files[0]), "utf8"),
    ) as T;
  } catch {
    return null;
  }
}

async function readLatestJsonLines<T>(
  directory: string,
  pattern: RegExp,
): Promise<T[] | null> {
  try {
    const files = (await readdir(directory))
      .filter((file) => pattern.test(file))
      .sort()
      .reverse();
    if (!files.length) return null;
    const contents = await readFile(path.join(directory, files[0]), "utf8");
    return contents
      .split(/\r?\n/)
      .filter(Boolean)
      .map((line) => JSON.parse(line) as T);
  } catch {
    return null;
  }
}

async function loadReports() {
  const apiRoot = process.env.OBSERVATORY_API_URL?.replace(/\/+$/, "");
  if (apiRoot) {
    const fetchData = async <T,>(endpoint: string): Promise<T | null> => {
      const response = await fetch(`${apiRoot}/api/v1/${endpoint}`, {
        cache: "no-store",
      });
      if (response.status === 503) return null;
      if (!response.ok)
        throw new Error(
          `Analytics API request failed for ${endpoint} (${response.status}).`,
        );
      const payload = parseApiResponse<T | null>(endpoint, await response.json());
      return payload.data;
    };
    const [analysis, coverage, paths, eventPage, crossSource, evaluation] =
      await Promise.all([
        fetchData<AnalysisReport>("overview"),
        fetchData<CoverageReport>("coverage"),
        fetchData<PathReport>("paths"),
        fetchData<{ items: UpstreamRouteEvent[] }>("route-events?limit=100"),
        fetchData<CrossSourceReport>("compare/sources"),
        fetchData<EvaluationReport>("research/evaluation"),
      ]);
    return {
      analysis,
      coverage,
      paths,
      upstreamEvents: eventPage?.items ?? null,
      crossSource,
      evaluation,
    };
  }
  const root = path.resolve(
    /* turbopackIgnore: true */ process.env.OBSERVATORY_DATA_DIR ??
      path.join(process.cwd(), "..", "data"),
  );
  const directory = path.join(root, "analysis");
  const [analysis, coverage, paths, upstreamEvents, crossSource, evaluation] =
    await Promise.all([
      readLatest<AnalysisReport>(directory, /^\d{8}\.json$/),
      readLatest<CoverageReport>(directory, /^duckdb-coverage-\d{8}\.json$/),
      readLatest<PathReport>(directory, /^path-analysis\.json$/),
      readLatestJsonLines<UpstreamRouteEvent>(
        path.resolve(root, "normalized"),
        /^geocables-route-events-.+\.jsonl$/,
      ),
      readLatest<CrossSourceReport>(
        directory,
        /^cross-source-comparison\.json$/,
      ),
      readLatest<EvaluationReport>(directory, /^detector-evaluation\.json$/),
    ]);
  return { analysis, coverage, paths, upstreamEvents, crossSource, evaluation };
}

function formatCount(value: number | undefined) {
  return value === undefined ? "—" : new Intl.NumberFormat("en").format(value);
}

function formatDate(value: string | null | undefined) {
  return value
    ? new Intl.DateTimeFormat("en", {
        dateStyle: "medium",
        timeZone: "UTC",
      }).format(new Date(value))
    : "Unavailable";
}

function formatDateTime(value: string | null | undefined) {
  return value
    ? new Intl.DateTimeFormat("en", {
        dateStyle: "medium",
        timeStyle: "medium",
        timeZone: "UTC",
      }).format(new Date(value))
    : "Unavailable";
}

function formatFixed(value: number | null | undefined, digits = 1) {
  return typeof value === "number" && Number.isFinite(value)
    ? value.toFixed(digits)
    : "—";
}

function formatMultiplier(value: number | null | undefined) {
  return typeof value === "number" && Number.isFinite(value)
    ? `${value.toFixed(2)}×`
    : "—";
}

function Status({ children }: { children: React.ReactNode }) {
  return (
    <span className="status">
      <span className="status-dot" />
      {children}
    </span>
  );
}

export default function Home() {
  return (
    <Suspense
      fallback={
        <main className="shell">
          <div className="loading-state" role="status">
            Loading the latest local snapshot…
          </div>
        </main>
      }
    >
      <Dashboard />
    </Suspense>
  );
}

async function Dashboard() {
  await io();
  const { analysis, coverage, paths, upstreamEvents, crossSource, evaluation } =
    await loadReports();
  const summary = analysis?.summary;
  const hasSnapshot = Boolean(summary);
  const recentAnomalies = [...(analysis?.anomalies ?? [])]
    .sort((a, b) =>
      b.observation_date_utc.localeCompare(a.observation_date_utc),
    )
    .slice(0, 6);
  const recentChangePoints = [...(analysis?.change_points ?? [])]
    .sort((a, b) => b.detection_date_utc.localeCompare(a.detection_date_utc))
    .slice(0, 6);
  const recentIncidents = [...(analysis?.incidents ?? [])]
    .sort((a, b) => b.candidate_start_utc.localeCompare(a.candidate_start_utc))
    .slice(0, 8);
  const countryCoverage = coverage?.probe_country_coverage ?? [];
  const recentPathChanges = [...(paths?.path_changes ?? [])]
    .sort((a, b) => b.after_timestamp_utc.localeCompare(a.after_timestamp_utc))
    .slice(0, 8);
  const recentUpstreamEvents = [...(upstreamEvents ?? [])]
    .sort((a, b) => b.detected_at_utc.localeCompare(a.detected_at_utc))
    .slice(0, 8);
  const maxCountryPoints = Math.max(
    1,
    ...countryCoverage.map((item) => item.measurement_points),
  );
  return (
    <main className="shell">
      <aside className="sidebar">
        <a className="brand" href="#overview" aria-label="Pathwatch overview">
          <span className="brand-mark">⌁</span>
          <span>
            PATHWATCH<small>INTERNET OBSERVATORY</small>
          </span>
        </a>
        <div className="nav-label">WORKSPACE</div>
        <nav aria-label="Main navigation">
          {sections.map((item, i) => (
            <Link
              key={item.label}
              className={`nav-item ${i === 0 ? "selected" : ""}`}
              href={item.href}
              aria-label={item.label}
            >
              <span className="nav-icon" aria-hidden="true">{item.icon}</span>
              {item.label}
              {i === 0 && <span className="nav-active" />}
            </Link>
          ))}
        </nav>
        <div className="sidebar-bottom">
          <div className="source-card">
            <div className="eyebrow">OBSERVATION STATUS</div>
            <div className="source-line">
              <span
                className={`status-dot ${hasSnapshot ? "connected" : "muted"}`}
              />
              {hasSnapshot
                ? "Historical snapshot loaded"
                : "No source data loaded"}
            </div>
            <p>
              {hasSnapshot
                ? "Local analysis artifacts are available."
                : "Collect and analyze a dataset to populate this workspace."}
            </p>
            <a href="#data-status">
              View data sources <span>↗</span>
            </a>
          </div>
          <div className="sidebar-foot">
            RESEARCH WORKSPACE <span>v0.1 · DEVELOPMENT</span>
          </div>
        </div>
      </aside>

      <section className="main-area" id="overview">
        <header className="topbar">
          <div className="breadcrumb">
            Observatory <span>/</span> <b>Overview</b>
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
              <div className="eyebrow kicker">GLOBAL NETWORK INTELLIGENCE</div>
              <h1>Path health overview</h1>
              <p className="subhead">
                Explore measured connectivity across networks, regions, and
                time.
              </p>
            </div>
            <Status>
              {hasSnapshot ? "Historical snapshot" : "Awaiting observations"}
            </Status>
          </div>
          <div className="notice" role="status">
            <span className="notice-icon">i</span>
            <div>
              <b>
                {hasSnapshot
                  ? "Historical GeoCables snapshot loaded"
                  : "No analysis artifact is available"}
              </b>
              <p>
                {hasSnapshot
                  ? `Observation period: ${formatDate(summary?.observation_from_utc)} – ${formatDate(summary?.observation_to_utc)} UTC. These are daily aggregates, not live measurements.`
                  : "Collect and analyze a supported source to populate this local overview. No operational metrics are estimated or substituted."}
              </p>
            </div>
            <a href="#data-status">
              {hasSnapshot ? "Source details" : "Explore sources"}{" "}
              <span>→</span>
            </a>
          </div>

          <CountryCoverageMap coverage={countryCoverage} />

          <div className="metric-grid" aria-label="Measurement coverage">
            {[
              [
                "DAILY OBSERVATIONS",
                formatCount(summary?.observations_read),
                hasSnapshot
                  ? `${formatCount(summary?.observations_with_median)} rows have median RTT`
                  : "No source data loaded",
              ],
              [
                "MEASUREMENT POINTS",
                formatCount(coverage?.summary.measurement_points),
                hasSnapshot
                  ? "Stable GeoCables probe IDs"
                  : "Coverage unavailable",
              ],
              [
                "OBSERVED PATHS",
                formatCount(summary?.paths_analyzed),
                hasSnapshot
                  ? "Probe, target, and country identities"
                  : "Analysis unavailable",
              ],
              [
                "ANOMALY CANDIDATES",
                formatCount(summary?.anomalies),
                hasSnapshot
                  ? "Statistical flags; cause unconfirmed"
                  : "No analysis available",
              ],
            ].map(([label, value, note]) => (
              <article className="metric-card" key={label}>
                <div className="metric-top">
                  <span>{label}</span>
                </div>
                <div className="metric-value">{value}</div>
                <div className="metric-note">
                  <span className="tiny-dash" />
                  {note}
                </div>
              </article>
            ))}
          </div>

          <section
            className="country-panel"
            aria-labelledby="country-coverage-title"
          >
            <div className="country-panel-heading">
              <div>
                <h3 id="country-coverage-title">
                  Measurement points by country
                </h3>
                <p>Counts of stable GeoCables probe IDs</p>
              </div>
              <span className="badge">
                {formatCount(coverage?.summary.measurement_points)} PROBES
              </span>
            </div>
            {countryCoverage.length ? (
              <div
                className="country-bars"
                role="list"
                aria-label="Measurement points by probe country"
              >
                {countryCoverage.map((item) => (
                  <div
                    className="country-bar-row"
                    role="listitem"
                    key={item.country_code}
                  >
                    <span className="country-code">{item.country_code}</span>
                    <span
                      className="bar-track"
                      role="progressbar"
                      aria-label={`${item.country_code} measurement points`}
                      aria-valuemin={0}
                      aria-valuemax={maxCountryPoints}
                      aria-valuenow={item.measurement_points}
                    >
                      <span
                        className="bar-fill"
                        style={{
                          width: `${(item.measurement_points / maxCountryPoints) * 100}%`,
                        }}
                      />
                    </span>
                    <b>{item.measurement_points}</b>
                    <small>{formatCount(item.observations)} observations</small>
                  </div>
                ))}
              </div>
            ) : (
              <div className="country-empty">
                Country coverage is unavailable until a DuckDB coverage report
                is generated.
              </div>
            )}
            <div className="panel-foot">
              Country codes are source metadata. No probe coordinates or more
              precise locations are inferred.
            </div>
          </section>

          <section
            className="panel anomaly-panel shift-panel"
            aria-labelledby="cross-source-title"
          >
            <div className="panel-heading">
              <div>
                <h2 id="cross-source-title">Independent source comparison</h2>
                <p>
                  GeoCables Google DNS aggregates and RIPE Atlas 8.8.8.8 pings
                  by source country and day
                </p>
              </div>
              <span className="state-pill">
                {crossSource
                  ? `${formatCount(crossSource.summary.matched_country_days)} MATCHED COUNTRY-DAYS`
                  : "NO COMPARISON REPORT"}
              </span>
            </div>
            {crossSource?.comparisons.length ? (
              <div className="table-scroll">
                <table>
                  <caption className="sr-only">
                    Same-country daily latency cohort summaries from GeoCables
                    and RIPE Atlas
                  </caption>
                  <thead>
                    <tr>
                      <th scope="col">DATE · COUNTRY</th>
                      <th scope="col">GEOCABLES DAILY MEDIAN</th>
                      <th scope="col">RIPE COHORT MEDIAN</th>
                      <th scope="col">DIFFERENCE</th>
                      <th scope="col">RIPE SAMPLE</th>
                    </tr>
                  </thead>
                  <tbody>
                    {crossSource.comparisons.map((item) => (
                      <tr key={`${item.date_utc}-${item.probe_country}`}>
                        <td>
                          <b>{formatDate(item.date_utc)}</b>
                          <span>{item.probe_country} · country cohort</span>
                        </td>
                        <td>
                          <b>
                            {formatFixed(
                              item.geocables.median_of_path_daily_medians_ms,
                            )}{" "}
                            ms
                          </b>
                          <span>
                            {item.geocables.probe_count} probes ·{" "}
                            {item.geocables.path_count} daily paths
                          </span>
                        </td>
                        <td>
                          <b>
                            {formatFixed(
                              item.ripe_atlas.median_of_probe_daily_medians_ms,
                            )}{" "}
                            ms
                          </b>
                          <span>
                            {item.ripe_atlas.probe_count} probes ·{" "}
                            {formatCount(
                              item.ripe_atlas.successful_rtt_samples,
                            )}{" "}
                            successful RTTs
                          </span>
                        </td>
                        <td>
                          <b>
                            {item.ripe_minus_geocables_ms > 0 ? "+" : "−"}
                            {formatFixed(
                              Math.abs(item.ripe_minus_geocables_ms),
                            )}{" "}
                            ms
                          </b>
                        </td>
                        <td>
                          {item.ripe_atlas.packet_loss_fraction === null
                            ? "Unavailable"
                            : `${formatFixed(item.ripe_atlas.packet_loss_fraction * 100)}% loss`}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            ) : (
              <p className="empty-table">
                Generate a bounded comparison report with{" "}
                <code>make compare-sources GEO_INPUT=... RIPE_INPUT=...</code>.
              </p>
            )}
            <div className="panel-foot">
              {crossSource?.comparison_scope ??
                "No cross-source report is available."}{" "}
              Cohort differences describe independently sampled populations;
              they do not establish paired route agreement or causation. Days
              without observations in both sources are omitted.
            </div>
          </section>

          <section
            className="panel anomaly-panel shift-panel"
            aria-labelledby="evaluation-title"
          >
            <div className="panel-heading">
              <div>
                <h2 id="evaluation-title">Synthetic detector evaluation</h2>
                <p>Chronological holdout with controlled injected changes</p>
              </div>
              <span className="state-pill">
                {evaluation
                  ? `${formatCount(evaluation.evaluation_design.eligible_path_series)} PATH SERIES`
                  : "NO EVALUATION"}
              </span>
            </div>
            {evaluation ? (
              <div className="table-scroll">
                <table>
                  <caption className="sr-only">
                    Detector recall on injected single-spike and persistent-step
                    cases
                  </caption>
                  <thead>
                    <tr>
                      <th scope="col">INJECTED SCENARIO</th>
                      <th scope="col">STATIC THRESHOLD</th>
                      <th scope="col">ROLLING MEDIAN</th>
                      <th scope="col">MAD</th>
                      <th scope="col">PERSISTENCE</th>
                    </tr>
                  </thead>
                  <tbody>
                    {(["single_spike", "persistent_step"] as const).map(
                      (scenario) => (
                        <tr key={scenario}>
                          <td>
                            <b>
                              {scenario === "single_spike"
                                ? "One-day spike"
                                : "Two-day step"}
                            </b>
                            <span>synthetic cases</span>
                          </td>
                          {(
                            [
                              "static_threshold",
                              "rolling_median",
                              "mad",
                              "persistence",
                            ] as const
                          ).map((detector) => {
                            const result =
                              evaluation.results[scenario][detector];
                            return (
                              <td key={detector}>
                                {result.recall_on_injected_cases === null
                                  ? "—"
                                  : `${(result.recall_on_injected_cases * 100).toFixed(1)}%`}
                                <span>
                                  {formatCount(result.detected_cases)} /{" "}
                                  {formatCount(result.synthetic_cases)} cases
                                </span>
                              </td>
                            );
                          })}
                        </tr>
                      ),
                    )}
                  </tbody>
                </table>
              </div>
            ) : (
              <p className="empty-table">
                Run <code>make evaluate-snapshot INPUT=...</code> to generate an
                explicitly labeled research report.
              </p>
            )}
            <div className="panel-foot">
              Synthetic-case recall is not real-world accuracy. Unmodified
              holdout observations have unknown labels; false-positive rate and
              precision are not estimated.
            </div>
          </section>

          <div className="lower-grid">
            <section className="panel source-panel" id="data-status">
              <div className="panel-heading">
                <div>
                  <h2>Data source status</h2>
                  <p>Source coverage and ingestion state</p>
                </div>
                <a
                  href="https://geocables.com/dataset"
                  target="_blank"
                  rel="noreferrer"
                >
                  Source details ↗
                </a>
              </div>
              <div className="source-row">
                <div className="source-logo geo">G</div>
                <div className="source-copy">
                  <b>GeoCables open dataset</b>
                  <span>Daily latency · routing events · exit networks</span>
                </div>
                <span className="state-pill">
                  {hasSnapshot ? "LOCAL SNAPSHOT" : "NOT LOADED"}
                </span>
              </div>
              <div className="source-row">
                <div className="source-logo ripe">R</div>
                <div className="source-copy">
                  <b>RIPE Atlas</b>
                  <span>Public ping and traceroute measurements</span>
                </div>
                <span className="state-pill">
                  {crossSource
                    ? "PING COMPARISON"
                    : paths
                      ? "TRACEROUTE SNAPSHOT"
                      : "SUPPORTED · NO SNAPSHOT"}
                </span>
              </div>
              <div className="panel-foot">
                {crossSource
                  ? `Country/day comparison loaded for ${crossSource.summary.matched_countries.join(", ") || "no countries"}. This is a cohort summary, not a live service.`
                  : hasSnapshot
                    ? "Local artifacts are used for this view. Cross-source latency comparison is not available."
                    : "Supported collectors require an explicitly selected source snapshot; no live service is connected."}
              </div>
            </section>

            <section className="panel anomaly-panel">
              <div className="panel-heading">
                <div>
                  <h2>Recent anomaly evidence</h2>
                  <p>
                    Latest candidate observations from the Rust baseline engine
                  </p>
                </div>
                <span className="state-pill">
                  {recentAnomalies.length
                    ? `${recentAnomalies.length} SHOWN`
                    : "NO FINDINGS"}
                </span>
              </div>
              {recentAnomalies.length ? (
                <div className="table-scroll">
                  <table>
                    <caption className="sr-only">
                      Recent latency anomaly candidates with observed and
                      baseline RTT
                    </caption>
                    <thead>
                      <tr>
                        <th scope="col">OBSERVED UTC</th>
                        <th scope="col">PATH</th>
                        <th scope="col">RTT</th>
                        <th scope="col">CHANGE</th>
                        <th scope="col">STATE</th>
                      </tr>
                    </thead>
                    <tbody>
                      {recentAnomalies.map((item, index) => (
                        <tr
                          key={`${item.probe_id}-${item.target}-${item.observation_date_utc}-${index}`}
                        >
                          <td>{formatDate(item.observation_date_utc)}</td>
                          <td>
                            <b>{item.probe_id}</b>
                            <span>{item.target}</span>
                          </td>
                          <td>
                            <b>{formatFixed(item.current_median_rtt_ms)} ms</b>
                            <span>
                              baseline{" "}
                              {formatFixed(item.baseline_median_rtt_ms)} ms
                            </span>
                          </td>
                          <td>
                            <b>{formatMultiplier(item.relative_increase)}</b>
                            <span>
                              {item.historical_points} baseline days ·{" "}
                              {item.current_samples} samples
                            </span>
                          </td>
                          <td>
                            <span
                              className={`anomaly-state ${item.classification}`}
                            >
                              {item.classification}
                            </span>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              ) : (
                <p className="empty-table">
                  No anomaly evidence is available for this snapshot.
                </p>
              )}
              <div className="panel-foot">
                Candidates show association with a statistical baseline, not a
                confirmed network fault or cause.
              </div>
            </section>
          </div>

          <section className="panel anomaly-panel shift-panel">
            <div className="panel-heading">
              <div>
                <h2>Persistent incident candidates</h2>
                <p>
                  Overlapping candidate paths and snapshot-bounded recovery evidence
                </p>
              </div>
              <span className="state-pill">
                {summary?.persistent_incidents !== undefined
                  ? `${formatCount(summary.persistent_incidents)} CANDIDATES · ${formatCount(summary.recovered_incidents)} RECOVERED`
                  : analysis
                    ? "INCIDENTS NOT IN REPORT"
                    : "NO ANALYSIS"}
              </span>
            </div>
            {recentIncidents.length ? (
              <div className="table-scroll">
                <table>
                  <caption className="sr-only">
                    Persistent latency candidate incidents and recovery evidence
                  </caption>
                  <thead>
                    <tr>
                      <th scope="col">CANDIDATE WINDOW UTC</th>
                      <th scope="col">PATH</th>
                      <th scope="col">BASELINE → PEAK RTT</th>
                      <th scope="col">RECOVERY EVIDENCE</th>
                    </tr>
                  </thead>
                  <tbody>
                    {recentIncidents.map((item) => (
                      <tr key={item.incident_id}>
                        <td>
                          <b>
                            {formatDate(item.candidate_start_utc)} →{" "}
                            {formatDate(item.candidate_end_utc)}
                          </b>
                          <span>
                            {item.candidate_days} observed candidate days
                          </span>
                        </td>
                        <td>
                          <b>
                            {item.probe_id}
                            {(item.affected_probe_ids?.length ?? 0) > 1
                              ? ` + ${item.affected_probe_ids!.length - 1} more`
                              : ""} → {item.target_country}
                          </b>
                          <span>{item.target}{item.state ? ` · ${item.state.replaceAll("_", " ")}` : ""}</span>
                        </td>
                        <td>
                          <b>
                            {formatFixed(item.baseline_median_rtt_ms)} →{" "}
                            {formatFixed(item.peak_median_rtt_ms)} ms
                          </b>
                        </td>
                        <td>
                          <b
                            className={
                              item.recovery_status === "recovered_in_snapshot"
                                ? "change-direction decrease"
                                : ""
                            }
                          >
                            {item.recovery_status === "recovered_in_snapshot"
                              ? "Recovered in snapshot"
                              : "No recovery evidence in snapshot"}
                          </b>
                          <span>
                            {item.recovery_start_utc && item.recovery_end_utc
                              ? `${formatDate(item.recovery_start_utc)} through ${formatDate(item.recovery_end_utc)} · median ${formatFixed(item.recovery_median_rtt_ms)} ms`
                              : "Later confirmation window unavailable"}
                          </span>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            ) : (
              <p className="empty-table">
                {analysis?.incidents
                  ? "No runs met the persistent incident threshold in this snapshot."
                  : "Regenerate the analysis report to include candidate incident evidence."}
              </p>
            )}
            <div className="panel-foot">
              Recovery requires consecutive adequately sampled days within
              the configured baseline tolerance. Missing evidence does not
              establish that an incident is active.
            </div>
          </section>

          <section className="panel anomaly-panel shift-panel">
            <div className="panel-heading">
              <div>
                <h2>Retrospective level shifts</h2>
                <p>Two-sided CUSUM signals confirmed by later observations</p>
              </div>
              <span className="state-pill">
                {recentChangePoints.length
                  ? `${recentChangePoints.length} SHOWN`
                  : "NO SHIFTS"}
              </span>
            </div>
            {recentChangePoints.length ? (
              <div className="table-scroll">
                <table>
                  <caption className="sr-only">
                    Retrospective change points with before and after daily
                    median RTT values
                  </caption>
                  <thead>
                    <tr>
                      <th scope="col">DETECTION UTC</th>
                      <th scope="col">PATH</th>
                      <th scope="col">BASELINE → CONFIRMED</th>
                      <th scope="col">SHIFT</th>
                      <th scope="col">CONFIRMATION WINDOW</th>
                    </tr>
                  </thead>
                  <tbody>
                    {recentChangePoints.map((item, index) => (
                      <tr
                        key={`${item.probe_id}-${item.target}-${item.detection_date_utc}-${index}`}
                      >
                        <td>
                          <b>{formatDate(item.detection_date_utc)}</b>
                          <span>Retrospective</span>
                        </td>
                        <td>
                          <b>
                            {item.probe_id} → {item.target_country}
                          </b>
                          <span>{item.target}</span>
                        </td>
                        <td>
                          <b>
                            {formatFixed(item.baseline_median_rtt_ms)} →{" "}
                            {formatFixed(item.confirmation_median_rtt_ms)} ms
                          </b>
                          <span>
                            {item.detection_mode} five-day confirmation
                          </span>
                        </td>
                        <td>
                          <b className={`change-direction ${item.direction}`}>
                            {item.absolute_shift_ms > 0 ? "+" : "−"}
                            {Math.abs(item.absolute_shift_ms).toFixed(1)} ms
                          </b>
                          <span>
                            {item.relative_shift === null
                              ? "relative shift undefined"
                              : `${item.relative_shift > 0 ? "+" : "−"}${Math.abs(item.relative_shift * 100).toFixed(1)}%`}
                          </span>
                        </td>
                        <td>
                          {formatDate(item.confirmation_start_utc)}
                          <span>
                            through {formatDate(item.confirmation_end_utc)} ·
                            CUSUM {formatFixed(item.cusum_statistic_ms)} /{" "}
                            {formatFixed(item.cusum_threshold_ms)}
                          </span>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            ) : (
              <p className="empty-table">
                No level shifts were confirmed in this snapshot.
              </p>
            )}
            <div className="panel-foot">
              Retrospective evidence uses observations after the detected
              transition. It describes a statistical level shift, not a
              confirmed cause.
            </div>
          </section>

          <section className="panel anomaly-panel shift-panel">
            <div className="panel-heading">
              <div>
                <h2>Upstream route events</h2>
                <p>Events reported by the GeoCables source detector</p>
              </div>
              <span className="state-pill">
                {upstreamEvents
                  ? `${formatCount(upstreamEvents.length)} SOURCE EVENTS`
                  : "NO EVENT SNAPSHOT"}
              </span>
            </div>
            {recentUpstreamEvents.length ? (
              <div className="table-scroll">
                <table>
                  <caption className="sr-only">
                    Recent upstream GeoCables route events, separate from this
                    application&apos;s statistical findings
                  </caption>
                  <thead>
                    <tr>
                      <th scope="col">DETECTED UTC</th>
                      <th scope="col">SOURCE EVIDENCE</th>
                      <th scope="col">PATH</th>
                      <th scope="col">CURRENT → REFERENCE RTT</th>
                      <th scope="col">DETAIL</th>
                    </tr>
                  </thead>
                  <tbody>
                    {recentUpstreamEvents.map((item, index) => (
                      <tr
                        key={`${item.detected_at_utc}-${item.event_type}-${index}`}
                      >
                        <td>
                          <b>{formatDateTime(item.detected_at_utc)}</b>
                          <span
                            className={`anomaly-state ${item.severity === "critical" ? "persistent" : "transient"}`}
                          >
                            {item.severity} ·{" "}
                            {item.event_type.replaceAll("_", " ")}
                          </span>
                        </td>
                        <td>
                          <b>GeoCables</b>
                          <span>Upstream detector result</span>
                        </td>
                        <td>
                          <b>
                            {item.source_city ||
                              item.probe_country ||
                              item.probe_id ||
                              "Source unspecified"}{" "}
                            →{" "}
                            {item.target_city ||
                              item.cable_name ||
                              "Target unspecified"}
                          </b>
                        </td>
                        <td>
                          <b>
                            {formatFixed(item.rtt_current_ms)} →{" "}
                            {formatFixed(item.rtt_baseline_ms)} ms
                          </b>
                          <span>{formatMultiplier(item.ratio)}</span>
                        </td>
                        <td>
                          {item.description}
                          {item.cable_page && (
                            <>
                              {" "}
                              ·{" "}
                              <a
                                href={item.cable_page}
                                target="_blank"
                                rel="noreferrer"
                              >
                                Cable source ↗
                              </a>
                            </>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            ) : (
              <p className="empty-table">
                {upstreamEvents
                  ? "No upstream events were published in this snapshot."
                  : "Collect and normalize the GeoCables route events dataset to view source evidence."}
              </p>
            )}
            <div className="panel-foot">
              These records come from the upstream detector and are not findings
              produced by this observatory.
            </div>
          </section>

          <section className="panel anomaly-panel shift-panel">
            <div className="panel-heading">
              <div>
                <h2>Traceroute path changes</h2>
                <p>
                  Adjacent RIPE Atlas traces with different IP-level
                  fingerprints
                </p>
              </div>
              <span className="state-pill">
                {paths
                  ? `${formatCount(paths.summary.path_change_candidates)} CANDIDATES`
                  : "NO TRACE REPORT"}
              </span>
            </div>
            {recentPathChanges.length ? (
              <div className="table-scroll">
                <table>
                  <caption className="sr-only">
                    Adjacent traceroute observations whose IP-level path
                    fingerprints differ
                  </caption>
                  <thead>
                    <tr>
                      <th scope="col">OBSERVED UTC</th>
                      <th scope="col">MEASUREMENT POINT</th>
                      <th scope="col">BEFORE → AFTER HOPS</th>
                      <th scope="col">SEQUENCE SIMILARITY</th>
                      <th scope="col">PATH FINGERPRINTS</th>
                    </tr>
                  </thead>
                  <tbody>
                    {recentPathChanges.map((item) => (
                      <tr key={`${item.path_id}-${item.after_timestamp_utc}`}>
                        <td>
                          <b>{formatDate(item.after_timestamp_utc)}</b>
                          <span>
                            Compared with{" "}
                            {formatDate(item.before_timestamp_utc)}
                          </span>
                        </td>
                        <td>
                          <b>Probe {item.probe_id}</b>
                          <span>{item.destination}</span>
                        </td>
                        <td>
                          <b>
                            {item.before.hop_count} → {item.after.hop_count}
                          </b>
                          <span>
                            {item.similarity.hop_count_difference > 0
                              ? "+"
                              : ""}
                            {item.similarity.hop_count_difference} hop
                            difference
                          </span>
                        </td>
                        <td>
                          <b>
                            {formatFixed(
                              item.similarity.sequence_similarity * 100,
                            )}
                            %
                          </b>
                          <span>
                            Edit similarity{" "}
                            {formatFixed(item.similarity.edit_similarity * 100)}
                            %
                          </span>
                        </td>
                        <td>
                          <code
                            title={`Before: ${item.before.canonical}\nAfter: ${item.after.canonical}`}
                          >
                            {item.before.canonical} → {item.after.canonical}
                          </code>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            ) : (
              <p className="empty-table">
                {paths
                  ? "No adjacent path changes were found in this traceroute snapshot."
                  : "Generate a report with make paths to inspect route-change candidates from a normalized RIPE Atlas traceroute snapshot."}
              </p>
            )}
            <div className="panel-foot">
              Path changes are candidates. Load balancing, missing responses,
              and measurement variation can change fingerprints without
              indicating a fault.
            </div>
          </section>

          <section className="pipeline-panel">
            <div className="section-row">
              <div>
                <h2>Analysis pipeline</h2>
                <p>Current local artifact processing state</p>
              </div>
              <span className="badge">
                {hasSnapshot ? "LOCAL PROCESSING COMPLETE" : "AWAITING DATA"}
              </span>
            </div>
            <div className="pipeline">
              <div className="pipeline-step">
                <i>01</i>
                <span>Collect source observations</span>
                <em>{hasSnapshot ? "Snapshot loaded" : "Pending"}</em>
              </div>
              <div className="pipeline-step">
                <i>02</i>
                <span>Normalize and validate</span>
                <em>{hasSnapshot ? "Rows available" : "Pending"}</em>
              </div>
              <div className="pipeline-step">
                <i>03</i>
                <span>Compare with historical baselines</span>
                <em>{hasSnapshot ? "Candidates computed" : "Pending"}</em>
              </div>
              <div className="pipeline-step">
                <i>04</i>
                <span>Publish analytical artifacts</span>
                <em>Local only</em>
              </div>
            </div>
          </section>
          <footer className="page-footer">
            <span>
              PATHWATCH <i>·</i> INTERNET PATH HEALTH OBSERVATORY
            </span>
            <span>
              Measurements and analysis will be attributed to their sources.
            </span>
          </footer>
        </div>
      </section>
    </main>
  );
}
