import { SectionPage } from "@/components/workspace/section-page";

export default function Page({ searchParams }: { searchParams: Promise<Record<string, string | string[] | undefined>> }) {
  return <SectionPage section="route-changes" searchParams={searchParams} />;
}
