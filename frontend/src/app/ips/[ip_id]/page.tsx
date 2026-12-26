import {publishedWorkPath} from '@/features/incubation/public_paths';
import type {Metadata} from 'next';
import Link from 'next/link';
import {cache} from 'react';
import {isAxiosError} from 'axios';
import {Layout} from '@/components/layout/layout';
import {Heading, Text} from '@/components/layout/typography';
import {Button} from '@/components/ui/button';
import {PublicIPNotes} from '@/features/incubation/public_ip_notes';
import {getServerRequestOptions} from '@/lib/request/server';
import {getPublishedIp} from '@/services/generated/api/works';

export const dynamic = 'force-dynamic';
type PageProps = {params: Promise<{ip_id: string}>};

const readPublicIP = cache(async (publicIpId: string) => {
  try {
    return await getPublishedIp({publicIpId}, await getServerRequestOptions());
  } catch (error) {
    if (isAxiosError(error) && error.response?.status === 404) return null;
    throw error;
  }
});

export async function generateMetadata({params}: PageProps): Promise<Metadata> {
  const ip = await readPublicIP((await params).ip_id);
  if (!ip) return {title: 'IP 暂未公开', robots: {index: false}};
  return {
    title: ip.name ?? '原创 IP',
    description: ip.works[0]?.intro.slice(0, 160),
  };
}

export default async function PublicIPPage({params}: PageProps) {
  const ip = await readPublicIP((await params).ip_id);
  return (
    <Layout as="article" className="portal-reader">
      <Text as="p" className="text-sm text-muted-foreground">
        原创 IP 档案
      </Text>
      <Heading className="text-4xl/tight font-bold" level={1}>
        {ip ? ip.name || '原创 IP' : 'IP 暂未公开'}
      </Heading>
      {ip && (
        <Layout as="section" flow="stack" className="gap-6">
          <Heading className="text-xl font-semibold" level={2}>
            已发布作品
          </Heading>
          {ip.works.map((work) => (
            <Layout
              as="article"
              key={work.workId}
              flow="stack"
              className="gap-3 rounded-xl border border-border p-5"
            >
              <Heading level={3}>
                <Link
                  className="text-primary underline"
                  href={publishedWorkPath(work.workId)}
                >
                  {work.title}
                </Link>
              </Heading>
              <Text as="p">{work.intro}</Text>
              <PublicIPNotes characters={work.characters} world={work.world} />
            </Layout>
          ))}
        </Layout>
      )}
      <Button asChild variant="outline">
        <Link href="/incubation">返回孵化中心</Link>
      </Button>
    </Layout>
  );
}
