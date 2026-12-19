"use client";

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  Activity,
  Map as MapIcon, Network, Waypoints, TriangleAlert, RadioTower, Globe,
  Workflow, GitCompare, Play, Radar, ListChecks, BookOpen, Settings, Menu,
  ChevronLeft,
  ChevronRight,
  Clock3,
  Database,
  Gauge,
  Info,
  LayoutDashboard,
  PanelRight,
  X,
} from "lucide-react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { useEffect, useState, type ReactNode } from "react";
import { applyPreferences, usePreferences } from "@/components/workspace/preferences";
import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { Tooltip } from "@/components/ui/tooltip";
import { useWorkspaceStore } from "@/state/workspace";

const sections = [
  { label: "Overview", href: "/", icon: LayoutDashboard },
  { label: "Latency Explorer", href: "/latency", icon: Gauge },
  { label: "Global map", href: "/map", icon: MapIcon },
  { label: "Path explorer", href: "/paths", icon: Network },
  { label: "Route changes", href: "/route-changes", icon: Waypoints },
  { label: "Anomalies", href: "/anomalies", icon: TriangleAlert },
  { label: "Incidents", href: "/incidents", icon: RadioTower },
  { label: "Regions", href: "/regions", icon: Globe },
  { label: "Exit networks", href: "/exit-networks", icon: Workflow },
  { label: "Source comparison", href: "/compare", icon: GitCompare },
  { label: "Replay", href: "/replay", icon: Play },
  { label: "Probes", href: "/probes", icon: Radar },
  { label: "Data quality", href: "/data-quality", icon: ListChecks },
  { label: "Methodology", href: "/methodology", icon: BookOpen },
  { label: "Settings", href: "/settings", icon: Settings },
  { label: "Data sources", href: "/#data-status", icon: Database },
];

export function WorkspaceShell({
  title,
  description,
  dataAvailable,
  children,
}: {
  title: string;
  description: string;
  dataAvailable: boolean;
  children: ReactNode;
}) {
  const pathname = usePathname();
  const [queryClient] = useState(
    () =>
      new QueryClient({
        defaultOptions: { queries: { staleTime: 30_000, retry: 1 } },
      }),
  );
  const [inspectionOpen, setInspectionOpen] = useState(false);
  const preferences = usePreferences();
  useEffect(() => { applyPreferences(preferences); }, [preferences]);
  const destination = (href: string) => href === "/latency" ? `/latency?metric=${preferences.metric}` : href;
  const collapsed = useWorkspaceStore((state) => state.sidebarCollapsed);
  const toggleSidebar = useWorkspaceStore((state) => state.toggleSidebar);

  return (
    <QueryClientProvider client={queryClient}>
      <main className={`shell${collapsed ? " shell-collapsed" : ""}`}>
        <aside className="sidebar" aria-label="Workspace navigation">
          <Link className="brand" href="/" aria-label="Pathwatch overview">
            <span className="brand-mark">⌁</span>
            <span className="brand-name">
              PATHWATCH<small>INTERNET OBSERVATORY</small>
            </span>
          </Link>
          <div className="nav-label">WORKSPACE</div>
          <nav aria-label="Main navigation">
            {sections.map(({ label, href, icon: Icon }) => {
              const active = href === "/" ? pathname === "/" : !href.includes("#") &&
                (pathname === href || pathname.startsWith(href + "/"));
              const link = (
                <Link
                  key={href}
                  className={`nav-item${active ? " selected" : ""}`}
                  href={destination(href)}
                  aria-label={label}
                  aria-current={active ? "page" : undefined}
                  title={collapsed ? label : undefined}
                >
                  <Icon className="nav-icon" aria-hidden="true" size={16} />
                  <span className="nav-copy">{label}</span>
                  {active && <span className="nav-active" />}
                </Link>
              );
              return collapsed ? (
                <Tooltip key={href} label={label}>
                  {link}
                </Tooltip>
              ) : link;
            })}
          </nav>
          <div className="sidebar-bottom">
            <div className="source-card">
              <div className="eyebrow">OBSERVATION STATUS</div>
              <div className="source-line">
                <span
                  className={`status-dot ${dataAvailable ? "connected" : "muted"}`}
                />
                {dataAvailable
                  ? "Historical snapshot loaded"
                  : "No source data loaded"}
              </div>
              <p>
                {dataAvailable
                  ? "Local analysis artifacts are available."
                  : "Collect and analyze a dataset to populate this workspace."}
              </p>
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
            <div className="toolbar-start">
              <details className="mobile-workspace-menu">
                <summary aria-label="Workspace navigation"><Menu size={19} /></summary>
                <nav aria-label="Mobile workspace navigation">{sections.map(({ label, href, icon: Icon }) =>
                  <Link key={href} href={destination(href)} aria-current={pathname === href ? "page" : undefined}>
                    <Icon size={16} aria-hidden="true" />{label}
                  </Link>)}</nav>
              </details>
              <Button
                className="toolbar-icon"
                variant="quiet"
                aria-label={collapsed ? "Expand navigation" : "Collapse navigation"}
                onClick={toggleSidebar}
              >
                {collapsed ? (
                  <ChevronRight size={17} />
                ) : (
                  <ChevronLeft size={17} />
                )}
              </Button>
              <div className="breadcrumb">
                <Link href="/">Observatory</Link>
                <span>/</span>
                <b>{title}</b>
              </div>
            </div>
            <div className="top-actions">
              <span className="utc">
                <Clock3 size={13} aria-hidden="true" /> TIMES DISPLAYED IN UTC
              </span>
              <Button
                className="toolbar-icon"
                variant="quiet"
                aria-label="Open workspace inspection panel"
                onClick={() => setInspectionOpen(true)}
              >
                <PanelRight size={16} aria-hidden="true" />
              </Button>
            </div>
          </header>
          <div className="content">{children}</div>
        </section>

        <Sheet
          open={inspectionOpen}
          onOpenChange={setInspectionOpen}
          title="Workspace inspection"
        >
          <div className="inspection-body">
            <div className="inspection-icon">
              <Activity size={18} aria-hidden="true" />
            </div>
            <h3>{title}</h3>
            <p>{description}</p>
            <div className="inspection-state">
              <span
                className={`status-dot ${dataAvailable ? "connected" : "muted"}`}
              />
              <span>
                {dataAvailable
                  ? "Snapshot artifacts available"
                  : "Snapshot artifacts unavailable"}
              </span>
            </div>
            <div className="inspection-note">
              <Info size={15} aria-hidden="true" />
              This local research view does not represent live Internet health.
            </div>
            <Button
              variant="quiet"
              className="inspection-close"
              onClick={() => setInspectionOpen(false)}
            >
              <X size={14} aria-hidden="true" />
              Close panel
            </Button>
          </div>
        </Sheet>
      </main>
    </QueryClientProvider>
  );
}
