import {connection} from 'next/server';
import {getServerSession} from '@/lib/auth/session';
import {SocialApp} from '@/features/social/social_app';
import {socialTitle, socialView} from '@/features/social/navigation';

export async function generateMetadata({searchParams}: PageProps<'/'>) {
  const {view} = await searchParams;
  const active = socialView(Array.isArray(view) ? view[0] : view);
  return {title: {absolute: socialTitle(active)}};
}

export default async function HomePage() {
  await connection();
  return <SocialApp user={await getServerSession()} />;
}
