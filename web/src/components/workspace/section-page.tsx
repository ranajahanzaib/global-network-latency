import { io } from "next/cache";
import Link from "next/link";
import { notFound } from "next/navigation";
import { Suspense } from "react";
import { WorkspaceShell } from "@/components/workspace-shell";
import { CountryMap } from "./country-map";
import { PreferencesPanel } from "./preferences";
import { loadView, sections, type Item, type Section } from "@/lib/workspace-views";

type Search = Record<string, string | string[] | undefined>;
type Props = { section: Section; params?: Promise<{ id: string }>; searchParams?: Promise<Search> };
const details = new Set<Section>(["paths", "anomalies", "incidents", "regions", "probes"]);
function display(value: unknown): string {
  if (value === null || value === undefined || value === "") return "Unavailable";
  if (typeof value === "number") return Number.isFinite(value) ? new Intl.NumberFormat("en", { maximumFractionDigits: 3 }).format(value) : "Unavailable";
  if (typeof value === "boolean") return value ? "Yes" : "No";
  if (typeof value === "string") return value;
  return JSON.stringify(value, null, 2);
}
function first(value: string | string[] | undefined) { return Array.isArray(value) ? value[0] ?? "" : value ?? ""; }
function Card({ item, expanded = false }: { item: Item; expanded?: boolean }) {
  return <article className="panel workspace-card">
    <div className="workspace-card-heading">
      <div><p className="eyebrow">{item.description}</p>
        <h2>{item.href && !expanded ? <Link href={item.href}>{item.title} <span aria-hidden="true">↗</span></Link> : item.title}</h2></div>
    </div>
    <dl className="workspace-fields">{item.fields.map(({ label, value }) => <div key={label}>
      <dt>{label}</dt><dd>{display(value)}</dd>
    </div>)}</dl>
    {expanded && <details className="workspace-raw"><summary>Source evidence</summary>
      <pre>{JSON.stringify(item.raw, null, 2)}</pre></details>}
  </article>;
}
function Methodology() {
  const methods = [
    ["Daily latency", "GeoCables publishes daily path aggregates. Median and percentile values describe those aggregates. Missing measurements remain unavailable."],
    ["Anomaly candidates", "The analysis compares each path with its prior observations using robust baseline thresholds. A candidate does not establish a cause."],
    ["Incidents", "Persistent candidates are grouped into incident evidence. Recovery requires later observations within the configured tolerance."],
    ["Source comparison", "Country and day cohorts can contain different probes and destinations. Comparisons do not establish identical routes."],
    ["Geography", "Country coverage uses source metadata. Probe coordinates and physical cable routes are not inferred."],
    ["Exit networks", "Observed trace counts describe measurement points. They cannot establish country wide traffic shares."],
  ];
  return <div className="workspace-cards">{methods.map(([title, body]) => <section className="panel workspace-card" key={title}>
    <h2>{title}</h2><p>{body}</p>
  </section>)}</div>;
}
async function Content({ section, params, searchParams }: Props) {
  await io();
  const id = params ? (await params).id : undefined;
  const search = searchParams ? await searchParams : {};
  const query = first(search.q).slice(0, 120).toLowerCase();
  const date = first(search.date);
  const page = Math.max(1, Math.min(10000, Number.parseInt(first(search.page), 10) || 1));
  const view = await loadView(section);
  if (id && !details.has(section)) notFound();
  const matches = id ? view.items.filter(i => section === "paths" ? i.href === `/paths/${encodeURIComponent(id)}` : i.id === id) : [];
  if (id && !matches.length && view.available && !view.truncated) notFound();
  const filtered = view.items.filter(i =>
    (!query || `${i.title} ${i.description} ${JSON.stringify(i.fields)}`.toLowerCase().includes(query)) &&
    (section !== "replay" || !/^\d{4}-\d\d-\d\d$/.test(date) || i.description.includes(date)));
  const size = 30, pages = Math.max(1, Math.ceil(filtered.length / size));
  const current = Math.min(page, pages);
  function pageHref(n: number) {
    const q = new URLSearchParams();
    if (query) q.set("q", query);
    if (date && section === "replay") q.set("date", date);
    q.set("page", String(n));
    return `/${section}?${q}`;
  }
  return <WorkspaceShell title={id ? `${sections[section]} detail` : sections[section]} description={view.note} dataAvailable={view.available}>
    <div className="page-heading workspace-heading"><div>
      <p className="eyebrow">OBSERVATORY WORKSPACE</p>
      <h1>{id ? `${sections[section]} detail` : sections[section]}</h1>
      <p>{view.note}</p>
    </div></div>
    {id && <Link className="workspace-link" href={`/${section}`}>← Back to {sections[section]}</Link>}
    {section === "settings" ? <PreferencesPanel /> : section === "methodology" ?
      (view.items.length ? <div className="workspace-cards">{view.items.map(i =>
        <section className="panel workspace-card" key={i.id}><h2>{i.title}</h2><p>{i.description}</p></section>)}</div> : <Methodology />) :
      !view.available || (id && !matches.length) ?
        <section className="panel workspace-empty" role="status"><h2>Data unavailable</h2>
          <p>Connect the analytics API or generate the required local snapshot report.</p>
          <Link className="workspace-link" href="/data-quality">View data quality</Link></section> :
      id ? <div className="workspace-cards">{matches.map((i, index) => <Card key={`${i.id}-${index}`} item={i} expanded />)}</div> :
      <>
        {section === "map" && <CountryMap items={view.items} />}
        <form className="workspace-filters" action={`/${section}`}>
          <label>Search <input name="q" defaultValue={query} placeholder="Filter observations" maxLength={120} /></label>
          {section === "replay" && <label>UTC date <input name="date" type="date" defaultValue={/^\d{4}-\d\d-\d\d$/.test(date) ? date : ""} /></label>}
          <button type="submit">Apply filters</button>
          <Link href={`/${section}`}>Clear</Link>
        </form>
        {!filtered.length ? <section className="panel workspace-empty" role="status">
          <h2>No matching observations</h2><p>The snapshot contains no entries matching this view.</p>
        </section> : <div className="workspace-cards">{filtered.slice((current - 1) * size, current * size).map((i, index) =>
          <Card key={`${i.id}-${index}`} item={i} />)}</div>}
        {pages > 1 && <nav className="workspace-pagination" aria-label="Results pages">
          {current > 1 && <Link href={pageHref(current - 1)}>Previous</Link>}
          <span>Page {current} of {pages}</span>
          {current < pages && <Link href={pageHref(current + 1)}>Next</Link>}
        </nav>}
      </>}
    {view.truncated && <p className="workspace-note" role="status">Some source records are unavailable or exceed the display limit.</p>}
    {view.snapshots.length > 0 && <p className="workspace-note">Snapshots · {view.snapshots.join(" · ")}</p>}
  </WorkspaceShell>;
}
export function SectionPage(props: Props) {
  return <Suspense fallback={<main className="shell"><div className="loading-state" role="status">Loading workspace data…</div></main>}>
    <Content {...props} />
  </Suspense>;
}
