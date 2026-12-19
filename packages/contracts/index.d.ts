/* Generated from schema.json. Run pnpm generate to update. */

export type MeasurementPoint = {
  id: string;
  source_id: string;
  source_identity: string;
  country: string | null;
  latitude: number | null;
  longitude: number | null;
  location_provenance: string | null;
};
export type CrossSourceMatch = {
  id: string;
  source_snapshot_id: string;
  left_observation_id: string;
  right_observation_id: string;
  scope: "path" | "country_day";
  comparable: boolean;
  limitations: string[];
};
export type ApiOverview = ApiEnvelope & {
  data: RustAnalysis;
  [k: string]: unknown;
};
export type ApiObject = ApiEnvelope & {
  data: {};
  [k: string]: unknown;
};
export type ApiArray = ApiEnvelope & {
  data: unknown[];
  [k: string]: unknown;
};
export type ApiPage = ApiEnvelope & {
  data: {
    items: {}[];
    pagination: {
      limit: number;
      total: number;
      next_cursor: string | null;
    };
    filters: {};
  };
  [k: string]: unknown;
};
export type ApiLatency = ApiEnvelope & {
  data: {
    probe_id: string;
    probe_country: string;
    target_country: string;
    target: string;
    metric: "median" | "p90" | "minimum" | "hops";
    metric_values: number[] | null;
    points: {
      date_utc: string;
      median_rtt_ms: number;
      p90_rtt_ms: number | null;
      minimum_rtt_ms: number | null;
      average_hops: number | null;
      path_count: number;
      sample_count: number;
    }[];
    pagination: {
      limit: number;
      total: number;
      next_cursor: string | null;
    };
    filters: {
      date_from: string;
      date_to: string;
    };
    aggregation: string;
  };
  [k: string]: unknown;
};
export type ApiLatencyOptions = ApiEnvelope & {
  data: {
    probes: {
      id: string;
      country: string;
    }[];
    target_countries: string[];
    targets: string[];
  };
  [k: string]: unknown;
};
export type ApiPipelineStatus = ApiEnvelope & {
  data: {
    stage: string;
    status: "available" | "unavailable";
    available: boolean;
  }[];
  [k: string]: unknown;
};
export type ApiExitNetworks = ApiEnvelope & {
  data: RustExitReport;
  [k: string]: unknown;
};
export type ApiPaths = ApiEnvelope & {
  data: RustPathReport;
  [k: string]: unknown;
};
export type ApiCoverage = ApiEnvelope & {
  data: {
    summary: {
      rows: number;
      measurement_points: number;
      [k: string]: unknown;
    };
    daily_coverage?: {}[];
    probe_country_coverage?: {}[];
    [k: string]: unknown;
  };
  [k: string]: unknown;
};
export type ApiComparison = ApiEnvelope & {
  data: {
    summary: {
      matched_country_days: number;
      [k: string]: unknown;
    };
    comparisons: {
      date_utc: string;
      probe_country: string;
      [k: string]: unknown;
    }[];
    [k: string]: unknown;
  };
  [k: string]: unknown;
};
export type ApiEvaluation = ApiEnvelope & {
  data: {
    evaluation_design: {
      eligible_path_series: number;
      [k: string]: unknown;
    };
    results: {};
    [k: string]: unknown;
  };
  [k: string]: unknown;
};
export type ApiQuality = ApiEnvelope & {
  data: {
    summary: {};
    daily_coverage: {}[];
    quantile_scope: string;
    [k: string]: unknown;
  };
  [k: string]: unknown;
};
export type ApiMethodology = ApiEnvelope & {
  data: {
    latency: string;
    anomalies: string;
    incidents: string;
    source_comparison: string;
    geography: string;
    [k: string]: unknown;
  };
  [k: string]: unknown;
};
export type ApiAnomalyPage = ApiPage & {
  data: {
    items: RustAnomaly[];
    [k: string]: unknown;
  };
  [k: string]: unknown;
};
export type ApiIncidentPage = ApiPage & {
  data: {
    items: RustIncident[];
    [k: string]: unknown;
  };
  [k: string]: unknown;
};
export type ApiPathChangePage = ApiPage & {
  data: {
    items: RustPathChange[];
    [k: string]: unknown;
  };
  [k: string]: unknown;
};
export type ApiRouteEventPage = ApiPage & {
  data: {
    items: GoRouteEvent[];
    [k: string]: unknown;
  };
  [k: string]: unknown;
};
export type ApiMapCoverage = ApiEnvelope & {
  data: ApiCountryCoverage[];
  [k: string]: unknown;
};
export type ApiSource =
  | {
      id: "geocables";
      name: string;
      available: boolean;
      analysis_report: string;
      coverage_report: string;
    }
  | {
      id: "ripe-atlas";
      name: string;
      available: boolean;
      role: string;
    };
export type ApiSources = ApiEnvelope & {
  data: ApiSource[];
  [k: string]: unknown;
};
export type ApiResource = ApiEnvelope & {
  data: {
    resource: string;
    items: {}[];
    summary: {};
    pagination?: {};
    filters?: {};
    [k: string]: unknown;
  };
  [k: string]: unknown;
};

export interface ObservatoryContracts {
  MeasurementSource: MeasurementSource;
  SourceSnapshot: SourceSnapshot;
  MeasurementPoint: MeasurementPoint;
  Destination: Destination;
  NetworkPath: NetworkPath;
  LatencyObservation: LatencyObservation;
  LatencyAggregate: LatencyAggregate;
  Traceroute: Traceroute;
  TracerouteHop: TracerouteHop;
  AutonomousSystem: AutonomousSystem;
  ExitNetworkObservation: ExitNetworkObservation;
  PathFingerprint: PathFingerprint;
  PathChange: PathChange;
  BaselineStatistic: BaselineStatistic;
  DetectedAnomaly: DetectedAnomaly;
  UpstreamEvent: UpstreamEvent;
  Incident: Incident;
  IncidentEvidence: IncidentEvidence;
  RecoveryEvent: RecoveryEvent;
  CrossSourceMatch: CrossSourceMatch;
  PipelineRun: PipelineRun;
  DataQualityReport: DataQualityReport;
  GoPing: GoPing;
  GoHopResponse: GoHopResponse;
  GoTraceHop: GoTraceHop;
  GoTrace: GoTrace;
  GoRouteEvent: GoRouteEvent;
  GoExitNetwork: GoExitNetwork;
  RustAnomaly: RustAnomaly;
  RustAnalysis: RustAnalysis;
  ApiEnvelope: ApiEnvelope;
  ApiOverview: ApiOverview;
  ApiObject: ApiObject;
  ApiArray: ApiArray;
  ApiPage: ApiPage;
  ApiLatency: ApiLatency;
  ApiLatencyOptions: ApiLatencyOptions;
  ApiPipelineStatus: ApiPipelineStatus;
  ApiHealth: ApiHealth;
  ApiError: ApiError;
  GoDaily: GoDaily;
  RustPathFingerprint: RustPathFingerprint;
  RustPathChange: RustPathChange;
  RustPathReport: RustPathReport;
  RustExitReport: RustExitReport;
  RustScoreFactor: RustScoreFactor;
  RustEvidenceScore: RustEvidenceScore;
  RustSignal: RustSignal;
  RustAdvancedReport: RustAdvancedReport;
  ApiExitNetworks: ApiExitNetworks;
  ApiPaths: ApiPaths;
  ApiCoverage: ApiCoverage;
  ApiComparison: ApiComparison;
  ApiEvaluation: ApiEvaluation;
  ApiQuality: ApiQuality;
  ApiMethodology: ApiMethodology;
  ApiAnomalyPage: ApiAnomalyPage;
  ApiIncidentPage: ApiIncidentPage;
  ApiPathChangePage: ApiPathChangePage;
  ApiRouteEventPage: ApiRouteEventPage;
  ApiCountryCoverage: ApiCountryCoverage;
  ApiMapCoverage: ApiMapCoverage;
  ApiSource: ApiSource;
  ApiSources: ApiSources;
  ApiResource: ApiResource;
}
export interface MeasurementSource {
  id: string;
  provider: string;
  dataset: string;
  attribution: string;
  terms_url: string | null;
}
export interface SourceSnapshot {
  id: string;
  source_id: string;
  sha256: string;
  fetched_at_utc: string;
  observation_from_utc: string | null;
  observation_to_utc: string | null;
  bytes: number;
}
export interface Destination {
  id: string;
  source_id: string;
  source_identity: string;
  label: string | null;
  country: string | null;
  address: string | null;
}
export interface NetworkPath {
  id: string;
  source_id: string;
  measurement_point_id: string;
  destination_id: string;
  direction: "outbound" | "inbound";
  address_family: ("ipv4" | "ipv6") | null;
  method: string | null;
}
export interface LatencyObservation {
  id: string;
  source_snapshot_id: string;
  path_id: string;
  observed_at_utc: string;
  samples: number;
  rtt_ms: number | null;
  sent: number | null;
  received: number | null;
}
export interface LatencyAggregate {
  id: string;
  source_snapshot_id: string;
  path_id: string;
  bucket_start_utc: string;
  bucket_end_utc: string;
  granularity: "day" | "hour";
  samples: number;
  median_rtt_ms: number | null;
  p90_rtt_ms: number | null;
  minimum_rtt_ms: number | null;
  average_hops: number | null;
}
export interface Traceroute {
  id: string;
  source_snapshot_id: string;
  path_id: string;
  observed_at_utc: string;
  measurement_id: string;
  destination_reached: boolean | null;
}
export interface TracerouteHop {
  id: string;
  source_snapshot_id: string;
  traceroute_id: string;
  position: number;
  address: string | null;
  asn: number | null;
  rtt_ms: number | null;
  timeout: boolean;
  late: boolean;
  errors: string[];
}
export interface AutonomousSystem {
  id: string;
  asn: number;
  name: string | null;
  metadata_source: string;
  observed_at_utc: string | null;
}
export interface ExitNetworkObservation {
  id: string;
  source_snapshot_id: string;
  measurement_point_id: string;
  observed_at_utc: string;
  asn: number | null;
  network_name: string | null;
  traces: number;
  share_pct: number | null;
}
export interface PathFingerprint {
  id: string;
  source_snapshot_id: string;
  path_id: string;
  traceroute_id: string;
  level: "ip" | "asn";
  sha256: string;
  canonical: string;
  hop_count: number;
}
export interface PathChange {
  id: string;
  source_snapshot_id: string;
  path_id: string;
  before_fingerprint_id: string;
  after_fingerprint_id: string;
  detected_at_utc: string;
  classification: "candidate" | "confirmed";
  similarity: number | null;
}
export interface BaselineStatistic {
  id: string;
  source_snapshot_id: string;
  path_id: string;
  as_of_utc: string;
  window_start_utc: string;
  window_end_utc: string;
  points: number;
  median_ms: number | null;
  mad_ms: number | null;
  lower_ms: number | null;
  upper_ms: number | null;
}
export interface DetectedAnomaly {
  id: string;
  source_snapshot_id: string;
  path_id: string;
  baseline_id: string;
  observed_at_utc: string;
  kind: "latency" | "tail_latency" | "hop_count" | "coverage" | "change_point";
  value: number | null;
  score: number | null;
}
export interface UpstreamEvent {
  id: string;
  source_snapshot_id: string;
  source_id: string;
  reported_at_utc: string;
  event_type: string;
  severity: string | null;
  description: string | null;
  path_id: string | null;
}
export interface Incident {
  id: string;
  source_snapshot_id: string;
  start_utc: string;
  end_utc: string | null;
  state: "suspected" | "detected" | "ongoing" | "improving" | "recovered" | "insufficient_data";
  path_ids: string[];
}
export interface IncidentEvidence {
  id: string;
  source_snapshot_id: string;
  incident_id: string;
  anomaly_id: string | null;
  path_change_id: string | null;
  observed_at_utc: string;
  description: string;
}
export interface RecoveryEvent {
  id: string;
  source_snapshot_id: string;
  incident_id: string;
  start_utc: string;
  confirmed_at_utc: string | null;
  evidence_ids: string[];
}
export interface PipelineRun {
  id: string;
  source_id: string;
  started_at_utc: string;
  finished_at_utc: string | null;
  status: "running" | "succeeded" | "failed";
  output_snapshot_ids: string[];
}
export interface DataQualityReport {
  id: string;
  source_snapshot_id: string;
  generated_at_utc: string;
  rows_read: number;
  rows_rejected: number;
  checks: {
    name: string;
    status: "pass" | "warn" | "fail";
    count: number;
  }[];
}
export interface GoPing {
  measurement_id: number;
  probe_id: number;
  probe_country?: string;
  timestamp_utc: string;
  address_family: 4 | 6;
  target?: string;
  destination_ip?: string;
  sent: number;
  received: number;
  timeouts: number;
  rtt_ms: number[] | null;
  errors?: string[];
}
export interface GoHopResponse {
  address?: string;
  rtt_ms?: number;
  timeout: boolean;
  late?: boolean;
  errors?: string[];
}
export interface GoTraceHop {
  position: number;
  error?: string;
  responses: GoHopResponse[] | null;
}
export interface GoTrace {
  measurement_id: number;
  probe_id: number;
  probe_country?: string;
  timestamp_utc: string;
  address_family: 4 | 6;
  target?: string;
  destination_ip?: string;
  protocol?: string;
  destination_ip_responded?: boolean;
  hops: GoTraceHop[] | null;
}
export interface GoRouteEvent {
  detected_at_utc: string;
  event_type: string;
  severity: string;
  source_city: string;
  target_city: string;
  cable_id: string;
  cable_name: string;
  rtt_current_ms: number | null;
  rtt_baseline_ms: number | null;
  ratio: number | null;
  description: string;
  cable_page: string;
  probe_country: string;
  probe_id: string;
}
export interface GoExitNetwork {
  observation_date_utc: string;
  probe_country: string;
  probe_id: string;
  exit_asn: string;
  exit_network: string;
  traces: number;
  share_pct: number;
}
export interface RustAnomaly {
  path_id: string;
  observation_date_utc: string;
  probe_id: string;
  target: string;
  target_country: string;
  current_median_rtt_ms: number;
  baseline_median_rtt_ms: number;
  baseline_mad_ms: number;
  robust_z_score: number | null;
  relative_increase: number | null;
  historical_points: number;
  current_samples: number;
  prior_samples: number;
  p90_rtt_ms: number | null;
  average_hops: number | null;
  target_recheck: boolean;
  consecutive_anomalous_observations: number;
  classification: "transient" | "persistent";
  [k: string]: unknown;
}
export interface RustAnalysis {
  schema_version?: number;
  generated_at_utc?: string;
  source_file?: string;
  source_kind?: string;
  summary: {
    observations_read: number;
    paths_analyzed?: number;
    [k: string]: unknown;
  };
  anomalies?: RustAnomaly[];
  incidents?: {}[];
  advanced_detectors?: RustAdvancedReport;
  [k: string]: unknown;
}
export interface RustAdvancedReport {
  config: {};
  signals: RustSignal[];
  coverage: {
    path_id: string;
    start_utc: string;
    end_utc: string;
    kind: "missing_coverage" | "declining_samples";
    baseline_samples: number;
    observed_samples: number | null;
    history_points: number;
    [k: string]: unknown;
  }[];
  clusters: {}[];
  [k: string]: unknown;
}
export interface RustSignal {
  path_id: string;
  date_utc: string;
  probe_id: string;
  kind: "median" | "online_shift" | "offline_shift" | "tail_divergence" | "hop_change";
  unit: "ms" | "hops";
  detection_mode: "prior_only" | "retrospective";
  baseline: number;
  current: number;
  history_points: number;
  samples: number;
  persistence: number;
  evidence_score: RustEvidenceScore;
  [k: string]: unknown;
}
export interface RustEvidenceScore {
  score: number | null;
  available_weight: number;
  factors: RustScoreFactor[];
  [k: string]: unknown;
}
export interface RustScoreFactor {
  name: string;
  value: number | null;
  weight: number;
  contribution: number | null;
  [k: string]: unknown;
}
export interface ApiEnvelope {
  data: unknown;
  snapshot_id?: string;
  generated_at_utc?: string;
  observation_range?: {
    from: string | null;
    to: string | null;
  };
  sources?: string[];
  sample_count?: number;
  coverage?: unknown;
  warnings?: string[];
}
export interface ApiHealth {
  status: "ok";
  service: string;
  generated_at_utc: string;
}
export interface ApiError {
  error: {
    code: string;
    message: string;
  };
}
export interface GoDaily {
  observation_date: string;
  probe_id: string;
  probe_country: string;
  target_city: string;
  target_country: string;
  samples: number;
  rtt_median_ms: number | null;
  rtt_p90_ms: number | null;
  rtt_min_ms: number | null;
  hops_avg: number;
  target_recheck: boolean;
}
export interface RustPathFingerprint {
  level: "ip" | "asn";
  sha256: string;
  canonical: string;
  hop_count: number;
  [k: string]: unknown;
}
export interface RustPathChange {
  path_id: string;
  measurement_id: number;
  probe_id: number;
  destination: string;
  address_family: 4 | 6;
  protocol: string | null;
  before_timestamp_utc: string;
  after_timestamp_utc: string;
  before: RustPathFingerprint;
  after: RustPathFingerprint;
  classification: string;
  [k: string]: unknown;
}
export interface RustPathReport {
  schema_version: number;
  generated_at_utc: string;
  source_file: string;
  source_kind: string;
  fingerprint_level?: "ip" | "asn";
  summary: {
    traces_read: number;
    paths_analyzed: number;
    unique_fingerprints: number;
    path_change_candidates: number;
    first_trace_utc: string;
    last_trace_utc: string;
    [k: string]: unknown;
  };
  path_changes: RustPathChange[];
  source_attribution?: string;
  enrichment_source?: string | null;
  enrichment_snapshot_utc?: string | null;
  trace_evidence?: {}[];
  [k: string]: unknown;
}
export interface RustExitReport {
  schema_version: number;
  source_attribution: string;
  source_file: string;
  normalized_sha256: string;
  source_manifest: unknown;
  share_basis: string;
  probe_days: {}[];
  country_days: {}[];
  daily_changes: {}[];
  country_daily_changes: {}[];
  range_comparison: {} | null;
  [k: string]: unknown;
}
export interface RustIncident {
  incident_id: string;
  path_id: string;
  probe_id: string;
  target: string;
  candidate_start_utc: string;
  candidate_end_utc: string;
  candidate_days: number;
  baseline_median_rtt_ms: number;
  peak_median_rtt_ms: number;
  recovery_status: string;
  [k: string]: unknown;
}
export interface ApiCountryCoverage {
  country_code: string | null;
  measurement_points: number;
  observations: number;
}

export interface ContractValidation {
  valid: boolean;
  errors: Array<{ instancePath: string; schemaPath: string; keyword: string; params: Record<string, unknown>; message?: string }>;
}
export declare function validateContract(name: keyof ObservatoryContracts, value: unknown): ContractValidation;
export declare function parseApiResponse<T = unknown>(endpoint: string, value: unknown): ApiEnvelope & { data: T };
export declare const endpoints: Readonly<Record<string, string>>;
export declare function resolveEndpoint(endpoint: string): string | undefined;
