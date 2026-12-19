import { SectionPage } from "@/components/workspace/section-page";

export default function Page({ params }: { params: Promise<{ code: string }> }) {
  return <SectionPage section="regions" params={params.then(({ code }) => ({ id: code }))} />;
}
