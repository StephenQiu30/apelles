import type {Metadata} from 'next';
import {getServerSession} from '@/lib/auth/session';
import {IncubationLanding} from '@/features/incubation/incubation_landing';
import {getServerRequestOptions} from '@/lib/request/server';
import {listPublishedWorks} from '@/services/generated/api/works';
export const metadata: Metadata = {
  title: '原创 IP 孵化中心',
  description: '看原创作品，也看它如何从设定、分镜走到成片。',
};
export default async function HomePage() {
  let works: Api.Release[] = [];
  let catalogFailed = false;
  try {
    works = await listPublishedWorks(await getServerRequestOptions());
  } catch {
    catalogFailed = true;
  }
  return (
    <IncubationLanding
      works={works}
      user={await getServerSession()}
      catalogFailed={catalogFailed}
    />
  );
}
