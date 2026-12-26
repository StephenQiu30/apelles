import {PortalFeature} from './portal_feature';
import {PortalAside} from '@/features/incubation/portal_aside';
import {Layout} from '@/components/layout/layout';
import {Heading, Text} from '@/components/layout/typography';
import Image from 'next/image';
import Link from 'next/link';
import {
  ArrowRightIcon,
  BookOpenIcon,
  ChevronRightIcon,
  ClapperboardIcon,
  LibraryBigIcon,
  MessageCircleIcon,
} from 'lucide-react';
import {Alert, AlertDescription} from '@/components/ui/alert';
import {Avatar, AvatarFallback} from '@/components/ui/avatar';
import {Badge} from '@/components/ui/badge';
import {Button} from '@/components/ui/button';
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from '@/components/ui/card';
import {Separator} from '@/components/ui/separator';
import {getUserInitials, type SessionUser} from '@/lib/auth/roles';
import {concept} from './concept';
import {publishedIPPath, publishedWorkPath} from './public_paths';

const shortcuts = [
  {label: '制作工作台', href: '/dashboard', Icon: ClapperboardIcon},
  {label: '我的学习', href: '/learning', Icon: BookOpenIcon},
  {label: '创作社区', href: '/community', Icon: MessageCircleIcon},
  {label: '个人资料', href: '/account', Icon: LibraryBigIcon},
] as const;

export function IncubationLanding({
  works,
  user,
  catalogFailed,
}: {
  works: Api.Release[];
  user: SessionUser | null;
  catalogFailed: boolean;
}) {
  const featured = works[0];
  const workHref = featured ? publishedWorkPath(featured.workId) : concept.href;
  return (
    <Layout data-full-width className="portal-home bg-background">
      <Layout className="layout-container flex flex-col gap-9 pt-4 pb-14 md:gap-11 md:pt-5">
        <Layout className="portal-columns">
          <PortalFeature
            featured={
              featured && {
                title: featured.title,
                intro: featured.intro,
                workId: featured.workId,
              }
            }
          />
          <Card surface="muted" className="portal-account border border-border">
            <CardHeader className="flex flex-col items-center text-center">
              <Avatar className="size-18 border border-border bg-background p-1">
                <AvatarFallback>
                  {user ? (
                    getUserInitials(user)
                  ) : (
                    <Image
                      src="/design/learnis-mark.svg"
                      alt=""
                      width={46}
                      height={46}
                    />
                  )}
                </AvatarFallback>
              </Avatar>
              <CardTitle as="h2" size="section">
                {user?.nickname || '我的创作空间'}
              </CardTitle>
              <CardDescription>
                {user ? 'Apelles 创作成员' : '登录后继续学习与制作'}
              </CardDescription>
            </CardHeader>
            <CardContent className="mt-auto grid grid-cols-4 gap-1 border-t border-border pt-3">
              {shortcuts.map(({label, href, Icon}) => (
                <Link href={href} key={href} className="portal-shortcut">
                  <Icon aria-hidden size={19} />
                  {label}
                </Link>
              ))}
            </CardContent>
            <CardFooter className="flex-col items-stretch gap-1">
              <Separator />
              <Button asChild variant="ghost" className="self-start">
                <Link href={user ? '/dashboard' : '/account'}>
                  {user ? '进入制作工作台' : '登录 Apelles'}
                  <ArrowRightIcon data-icon="inline-end" />
                </Link>
              </Button>
            </CardFooter>
          </Card>
        </Layout>

        <Layout className="portal-columns items-start">
          <Layout as="section" aria-labelledby="production" className="min-w-0">
            <Layout className="portal-section-heading">
              <Heading level={2} id="production" tabIndex={-1}>
                精选制作拆解
              </Heading>
              <Link href={concept.href + '#production-notes'}>
                完整拆解 <ChevronRightIcon size={15} />
              </Link>
            </Layout>
            <Layout className="portal-study-grid">
              {concept.breakdown.map(
                ({title, image, anchor, stage, note, excerpt}) => (
                  <Layout as="article" key={anchor} className="min-w-0">
                    <Link
                      href={concept.href + '#' + anchor}
                      className="portal-study-heading group"
                    >
                      <Layout className="portal-study-art">
                        <Image src={image} alt="" width={320} height={180} />
                        <Text>{stage}</Text>
                      </Layout>
                      <Heading
                        level={3}
                        className="text-base/6 font-semibold group-hover:underline"
                      >
                        {title}
                      </Heading>
                    </Link>
                    <Text as="p" className="portal-study-excerpt">
                      {excerpt}
                    </Text>
                    <Text as="p" className="text-sm/7 text-muted-foreground">
                      {note}
                    </Text>
                  </Layout>
                ),
              )}
            </Layout>
          </Layout>
          <PortalAside title="IP 制作专栏">
            <Link href={concept.href} className="portal-mini-poster">
              <Image
                src={concept.breakdown[1].image}
                alt=""
                fill
                sizes="(min-width: 1024px) 320px, 100vw"
                className="object-cover"
              />
              <Text>雨停之前 · 概念档案</Text>
            </Link>
            {featured && (
              <Link
                className="portal-list-link"
                href={publishedIPPath(featured.publicIpId)}
              >
                本期 IP 档案 <ChevronRightIcon size={15} />
              </Link>
            )}
            {featured && (
              <Link className="portal-list-link" href={workHref + '#breakdown'}>
                本期公开拆解 <ChevronRightIcon size={15} />
              </Link>
            )}
            {concept.breakdown.map(({anchor, stage}) => (
              <Link
                className="portal-list-link"
                key={anchor}
                href={concept.href + '#' + anchor}
              >
                {stage}制作手记 <ChevronRightIcon size={15} />
              </Link>
            ))}
            <Link className="portal-list-link" href="/courses">
              创作学习资源 <ChevronRightIcon size={15} />
            </Link>
          </PortalAside>
        </Layout>
        <Layout className="portal-columns items-start">
          <Layout as="section" id="works" tabIndex={-1}>
            <Layout className="portal-section-heading">
              <Heading level={2}>原创作品</Heading>
            </Layout>
            {works.length ? (
              works.map((w) => (
                <Layout
                  key={w.workId}
                  className="flex flex-wrap items-center justify-between gap-2 border-t border-border py-4"
                >
                  <Link
                    href={publishedWorkPath(w.workId)}
                    className="font-medium hover:underline"
                  >
                    {w.title}
                  </Link>
                  <Button asChild variant="link">
                    <Link href={publishedIPPath(w.publicIpId)}>
                      查看 IP 档案
                    </Link>
                  </Button>
                </Layout>
              ))
            ) : (
              <Layout className="flex flex-wrap items-center justify-between gap-3 border-t border-border py-4">
                <Link
                  href={concept.href}
                  className="font-medium hover:underline"
                >
                  {concept.title}
                </Link>
                <Badge variant="secondary">
                  {catalogFailed ? '概念档案' : '样片准备中'}
                </Badge>
              </Layout>
            )}
            {catalogFailed && (
              <Alert>
                <AlertDescription>
                  作品目录暂时无法读取。
                  <Layout as="a" href="/incubation" className="underline">
                    重新加载
                  </Layout>
                </AlertDescription>
              </Alert>
            )}
          </Layout>
          <PortalAside title="授权共创" id="co-create">
            <Text as="p" className="text-sm/6 text-muted-foreground">
              {featured
                ? '围绕原作讨论，按题目使用获准素材投稿。'
                : '共创题目尚未开放，可先阅读首发 IP 的概念档案。'}
            </Text>
            {featured ? (
              <>
                <Link
                  className="portal-list-link"
                  href={workHref + '/discussion'}
                >
                  作品讨论 <ChevronRightIcon size={15} />
                </Link>
                <Link className="portal-list-link" href={workHref + '/remixes'}>
                  作品二创 <ChevronRightIcon size={15} />
                </Link>
              </>
            ) : (
              <Link className="portal-list-link" href={concept.href}>
                查看 IP 档案 <ChevronRightIcon size={15} />
              </Link>
            )}
          </PortalAside>
        </Layout>
      </Layout>
    </Layout>
  );
}
