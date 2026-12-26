import {PortalAside} from '@/features/incubation/portal_aside';
import {
  publishedIPPath,
  publishedWorkPath,
} from '@/features/incubation/public_paths';
import {VideoPlayer} from '@/components/media/course_video';
import {WorkEvidencePanel} from '@/features/studio/work_evidence_panel';
import Link from 'next/link';
import {isAxiosError} from 'axios';
import {Button} from '@/components/ui/button';
import {Layout} from '@/components/layout/layout';
import {Heading, Text} from '@/components/layout/typography';
import {getServerRequestOptions} from '@/lib/request/server';
import {getPublishedWork} from '@/services/generated/api/works';

export const dynamic = 'force-dynamic';
export const metadata = {title: '原创作品'};
export default async function PublishedWorkPage({
  params,
}: {
  params: Promise<{work_id: string}>;
}) {
  const {work_id: workId} = await params;
  let work: Api.Release;
  try {
    work = await getPublishedWork({workId}, await getServerRequestOptions());
  } catch (error) {
    if (!isAxiosError(error) || error.response?.status !== 404) throw error;
    return (
      <Layout as="section" className="mx-auto max-w-4xl space-y-4 py-16">
        <Heading level={1}>作品暂未公开</Heading>
        <Button asChild variant="outline">
          <Link href="/incubation">返回孵化中心</Link>
        </Button>
      </Layout>
    );
  }
  return (
    <Layout as="article" className="portal-reader">
      <Text as="p" className="text-sm text-muted-foreground">
        已发布作品 · {work.version}
      </Text>
      <Heading className="text-4xl/tight font-bold" level={1}>
        {work.title}
      </Heading>
      <Link
        className="text-primary underline"
        href={publishedIPPath(work.publicIpId)}
      >
        {work.ipName ? work.ipName + ' · IP 专页' : '所属 IP 专页'}
      </Link>
      <Text as="p">{work.intro}</Text>
      <Layout className="portal-work-grid">
        <Layout className="min-w-0">
          <VideoPlayer
            className="aspect-video w-full rounded-xl bg-black"
            controls
            preload="none"
            src={work.mediaUrl}
            aria-label={work.title}
          />
        </Layout>
        <PortalAside title="作品目录">
          <Layout as="a" href="#breakdown" className="portal-list-link">
            制作拆解
          </Layout>
          <Layout as="a" href="#transcript" className="portal-list-link">
            对白与字幕
          </Layout>
          <Layout as="a" href="#credits" className="portal-list-link">
            素材署名
          </Layout>
        </PortalAside>
      </Layout>
      <Layout as="section" id="transcript">
        <Heading level={2}>对白与字幕</Heading>
        <Layout as="ol">
          {work.transcript.map((line, i) => (
            <Layout as="li" key={i}>
              {line}
            </Layout>
          ))}
        </Layout>
      </Layout>
      <Layout as="section">
        <Heading level={2} id="breakdown">
          制作拆解
        </Heading>
        <Text as="p" className="whitespace-pre-wrap">
          {work.breakdown}
        </Text>
      </Layout>
      <Layout as="section">
        <Heading id="credits" level={2}>
          素材署名
        </Heading>
        {work.credits.map((c) => (
          <Text key={c.credit + ' ' + c.scope} as="p">
            {c.credit} · {c.scope}
          </Text>
        ))}
      </Layout>
      <Layout flow="row" className="flex-wrap gap-3">
        <Button asChild>
          <Link href={publishedWorkPath(workId) + '/discussion'}>作品讨论</Link>
        </Button>
        <Button asChild variant="outline">
          <Link href={publishedWorkPath(workId) + '/remixes'}>作品二创</Link>
        </Button>
      </Layout>
      <WorkEvidencePanel workId={workId} />
      <Button asChild variant="outline">
        <Link href="/incubation">返回孵化中心</Link>
      </Button>
    </Layout>
  );
}
