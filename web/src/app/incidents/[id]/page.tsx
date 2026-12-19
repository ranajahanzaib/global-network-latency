import { SectionPage } from "@/components/workspace/section-page";

export default function Page({ params }: { params: Promise<{ id: string }> }) {
  return <SectionPage section="incidents" params={params} />;
}
