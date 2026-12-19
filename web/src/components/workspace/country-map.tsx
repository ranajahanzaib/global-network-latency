import worldMap from "@/data/world-countries-110m.json";
import type { Item } from "@/lib/workspace-views";

type Feature = {
  properties: { countryCode: string; name: string };
  geometry: { type: string; coordinates: number[][][] | number[][][][] } | null;
};
function shape(feature: Feature): string {
  if (!feature.geometry) return "";
  const polygons = feature.geometry.type === "Polygon"
    ? [feature.geometry.coordinates as number[][][]] : feature.geometry.coordinates as number[][][][];
  return polygons.map(polygon => polygon.map(ring => ring.map(([lon, lat], index) =>
    `${index ? "L" : "M"}${((lon + 180) / 360 * 960).toFixed(1)},${((90 - lat) / 180 * 500).toFixed(1)}`
  ).join(" ") + " Z").join(" ")).join(" ");
}
export function CountryMap({ items }: { items: Item[] }) {
  const counts = new Map(items.map(i => [i.id, Number(i.fields[0]?.value) || 0]));
  const max = Math.max(1, ...counts.values());
  const features = (worldMap as unknown as { features: Feature[] }).features;
  return <section className="map-panel" aria-labelledby="coverage-map-title">
    <div className="map-panel-heading"><div><h2 id="coverage-map-title">Country coverage</h2>
      <p>Choose a country with observations to inspect its coverage.</p></div></div>
    <div className="map-canvas"><svg className="world-map" viewBox="0 0 960 500" aria-label="Country coverage map">
      {features.map((feature, index) => {
        const code = feature.properties.countryCode?.toUpperCase() ?? "";
        const count = counts.get(code) ?? 0;
        const fill = count ? `rgba(86,217,192,${0.25 + 0.75 * Math.sqrt(count / max)})` : "#172129";
        const path = <path d={shape(feature)} fill={fill}><title>{feature.properties.name} · {count} measurement points</title></path>;
        return count ? <a key={index} href={`/regions/${code}`} aria-label={`${feature.properties.name}, ${count} measurement points`}>{path}</a>
          : <g key={index}>{path}</g>;
      })}
    </svg></div>
    <p className="workspace-note">Brighter shading indicates more observed measurement points. Gray indicates no coverage in this snapshot.</p>
  </section>;
}
