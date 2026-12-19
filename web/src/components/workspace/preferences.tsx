"use client";
import { useState, useSyncExternalStore } from "react";
import Link from "next/link";

const key = "pathwatch-preferences";
export type Preferences = { metric: "median" | "p90" | "minimum" | "hops"; density: "comfortable" | "compact" };
const defaults: Preferences = { metric: "median", density: "comfortable" };
function parsePreferences(raw: string): Preferences {
  try {
    const value = JSON.parse(raw) as Partial<Preferences>;
    return {
      metric: ["median", "p90", "minimum", "hops"].includes(value.metric ?? "") ? value.metric! : defaults.metric,
      density: value.density === "compact" ? "compact" : "comfortable",
    };
  } catch { return defaults; }
}
export function applyPreferences(value: Preferences) {
  document.documentElement.dataset.density = value.density;
}
const serializedDefaults = JSON.stringify(defaults);
function subscribe(callback: () => void) {
  window.addEventListener("storage", callback);
  window.addEventListener("pathwatch-preferences-changed", callback);
  return () => {
    window.removeEventListener("storage", callback);
    window.removeEventListener("pathwatch-preferences-changed", callback);
  };
}
function snapshot() {
  try { return localStorage.getItem(key) ?? serializedDefaults; } catch { return serializedDefaults; }
}
export function usePreferences(): Preferences {
  const raw = useSyncExternalStore(subscribe, snapshot, () => serializedDefaults);
  return parsePreferences(raw);
}
export function PreferencesPanel() {
  const preferences = usePreferences();
  const [saved, setSaved] = useState(false);
  function save(value: Preferences) {
    try {
      localStorage.setItem(key, JSON.stringify(value));
      window.dispatchEvent(new Event("pathwatch-preferences-changed"));
      setSaved(true);
    } catch { setSaved(false); }
    applyPreferences(value);
  }
  return <section className="panel workspace-settings">
    <h2>Workspace preferences</h2>
    <label>Preferred latency metric
      <select value={preferences.metric} onChange={e => save({ ...preferences, metric: e.target.value as Preferences["metric"] })}>
        <option value="median">Median RTT</option><option value="p90">P90 RTT</option>
        <option value="minimum">Minimum RTT</option><option value="hops">Average hops</option>
      </select>
    </label>
    <label>Table density
      <select value={preferences.density} onChange={e => save({ ...preferences, density: e.target.value as Preferences["density"] })}>
        <option value="comfortable">Comfortable</option><option value="compact">Compact</option>
      </select>
    </label>
    <p role="status">{saved ? "Preferences saved in this browser." : "Preferences apply to this browser."}</p>
    <Link className="workspace-link" href={`/latency?metric=${preferences.metric}`}>Open latency explorer</Link>
  </section>;
}
