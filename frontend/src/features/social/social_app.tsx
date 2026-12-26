'use client';

import {useEffect, useState, type MouseEvent} from 'react';
import Image from 'next/image';
import Link from 'next/link';
import {useSearchParams} from 'next/navigation';
import {
  House,
  Search,
  Orbit,
  Send,
  Heart,
  BookOpen,
  UserRound,
  Menu,
  Plus,
  Moon,
  Sun,
  LogIn,
  UserRoundCog,
  Clapperboard,
  MessagesSquare,
  ChevronRight,
  type LucideIcon,
} from 'lucide-react';
import {cn} from 'cn';
import {Layout} from '@/components/layout/layout';
import {Heading, Text} from '@/components/layout/typography';
import {Button} from '@/components/ui/button';
import {
  NavigationMenu,
  NavigationMenuList,
  NavigationMenuItem,
  NavigationMenuLink,
} from '@/components/ui/navigation-menu';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
  DropdownMenuItem,
  DropdownMenuSeparator,
} from '@/components/ui/dropdown-menu';
import {Tooltip, TooltipTrigger, TooltipContent} from '@/components/ui/tooltip';
import {
  Sheet,
  SheetContent,
  SheetTitle,
  SheetHeader,
  SheetDescription,
  SheetTrigger,
} from '@/components/ui/sheet';
import {
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
  DialogTrigger,
} from '@/components/ui/dialog';
import type {SessionUser} from '@/lib/auth/roles';
import {SocialProvider, useSocial, useLocalState} from './context';
import {
  destination,
  sections,
  socialView,
  socialTitle,
  views,
  type SocialView,
} from './navigation';
import {SocialFeed} from './feed';
import {ACTIVITY, INITIAL_POSTS, type Post} from './feed/model';
import {SocialKnowledge} from './knowledge';
import {SocialChat} from './chat';
import './social.css';

const icons: Record<SocialView, LucideIcon> = {
  home: House,
  explore: Search,
  agents: Orbit,
  messages: Send,
  activity: Heart,
  knowledge: BookOpen,
  profile: UserRound,
};
const compact: SocialView[] = [
  'home',
  'explore',
  'agents',
  'messages',
  'profile',
];
function intercept(event: MouseEvent<HTMLAnchorElement>) {
  if (
    event.metaKey ||
    event.ctrlKey ||
    event.altKey ||
    event.shiftKey ||
    event.button !== 0
  )
    return false;
  event.preventDefault();
  return true;
}

function ActivityDot() {
  const {user} = useSocial();
  const [seen] = useLocalState<string[]>('seen-activity', []);
  const [hidden] = useLocalState<string[]>('hidden', []);
  const [entries] = useLocalState<Post[]>('posts', INITIAL_POSTS);
  if (
    user ||
    !ACTIVITY.some(
      (notice) =>
        !seen.includes(notice.id) &&
        (!notice.post ||
          (!hidden.includes(notice.post) &&
            entries.some((p) => p.id === notice.post))),
    )
  )
    return null;
  return (
    <Text
      aria-hidden
      className="absolute right-2 top-1.5 size-2 rounded-full bg-blue-500 ring-2 ring-background"
    />
  );
}

function SectionLinks({
  active,
  mode,
  onChoose,
}: {
  active: SocialView;
  mode: 'rail' | 'mobile' | 'sheet';
  onChoose?: () => void;
}) {
  const {go} = useSocial();
  const horizontal = mode === 'mobile';
  return (
    <NavigationMenu
      viewport={false}
      aria-label="主导航"
      orientation={horizontal ? 'horizontal' : 'vertical'}
      className={cn(
        'max-w-none flex-none',
        mode !== 'rail' && 'w-full [&>div]:w-full',
      )}
    >
      <NavigationMenuList
        className={cn(
          horizontal ? 'w-full' : 'flex-col gap-1.5',
          mode === 'rail' && 'gap-2',
        )}
      >
        {(horizontal ? compact : views).map((view) => {
          const Icon = icons[view];
          const selected = view === active;
          const item = (
            <NavigationMenuLink
              active={selected}
              asChild
              className={cn(
                'relative min-h-11 min-w-11 justify-center rounded-xl text-muted-foreground hover:text-foreground data-active:bg-transparent data-active:text-foreground',
                mode === 'rail'
                  ? 'h-12 w-14'
                  : mode === 'sheet'
                    ? 'w-full flex-row justify-start gap-4 px-4 text-base'
                    : 'h-12 w-full',
                selected && mode === 'sheet' && 'bg-muted font-semibold',
              )}
            >
              <Layout
                as="a"
                href={destination(view)}
                aria-label={sections[view]}
                onClick={(event: MouseEvent<HTMLAnchorElement>) => {
                  if (intercept(event)) {
                    onChoose?.();
                    go(view);
                  }
                }}
              >
                <Icon
                  className="size-[25px]"
                  strokeWidth={selected ? 2.45 : 1.8}
                  aria-hidden
                />
                {mode === 'sheet' && sections[view]}
                {view === 'activity' && mode === 'rail' && <ActivityDot />}
              </Layout>
            </NavigationMenuLink>
          );
          return (
            <NavigationMenuItem
              key={view}
              className={cn(
                mode === 'sheet' && 'w-full',
                horizontal && 'flex-1',
              )}
            >
              {mode === 'rail' ? (
                <Tooltip delayDuration={250}>
                  <TooltipTrigger asChild>{item}</TooltipTrigger>
                  <TooltipContent side="right">{sections[view]}</TooltipContent>
                </Tooltip>
              ) : (
                item
              )}
            </NavigationMenuItem>
          );
        })}
      </NavigationMenuList>
    </NavigationMenu>
  );
}

function AccountActions({night, toggle}: {night: boolean; toggle: () => void}) {
  const {user} = useSocial();
  return (
    <>
      <DropdownMenuItem onSelect={toggle}>
        {night ? <Sun /> : <Moon />}
        {night ? '浅色外观' : '深色外观'}
      </DropdownMenuItem>
      <DropdownMenuItem asChild>
        <Link href="/community">
          <MessagesSquare />
          讨论区
        </Link>
      </DropdownMenuItem>
      <DropdownMenuItem asChild>
        <Link href="/incubation">
          <Clapperboard />
          原创作品
        </Link>
      </DropdownMenuItem>
      <DropdownMenuSeparator />
      <DropdownMenuItem asChild>
        <Link href="/account">
          {user ? <UserRoundCog /> : <LogIn />}
          {user ? '账户设置' : '登录或注册'}
        </Link>
      </DropdownMenuItem>
    </>
  );
}

function MobileMenu({
  active,
  night,
  toggle,
}: {
  active: SocialView;
  night: boolean;
  toggle: () => void;
}) {
  const [open, setOpen] = useState(false);
  const {user, go, setComposeOpen} = useSocial();
  return (
    <Sheet open={open} onOpenChange={setOpen}>
      <SheetTrigger asChild>
        <Button variant="ghost" size="icon-lg" aria-label="打开菜单">
          <Menu className="size-6" />
        </Button>
      </SheetTrigger>
      <SheetContent
        side="left"
        className="w-72 gap-3 overflow-y-auto px-3 pb-6"
      >
        <SheetHeader>
          <SheetTitle>Apelles</SheetTitle>
          <SheetDescription className="sr-only">
            切换页面和账户
          </SheetDescription>
        </SheetHeader>
        <SectionLinks
          active={active}
          mode="sheet"
          onChoose={() => setOpen(false)}
        />
        <Layout flow="stack" className="gap-1 border-t pt-2">
          <Button
            className="justify-start"
            variant="ghost"
            onClick={() => {
              setOpen(false);
              go('home');
              setComposeOpen(true);
            }}
          >
            <Plus />
            发布新帖
          </Button>
          <Button className="justify-start" variant="ghost" onClick={toggle}>
            {night ? <Sun /> : <Moon />}
            {night ? '浅色外观' : '深色外观'}
          </Button>
          <Button className="justify-start" variant="ghost" asChild>
            <Link href="/community">
              <MessagesSquare />
              讨论区
            </Link>
          </Button>
          <Button className="justify-start" variant="ghost" asChild>
            <Link href="/incubation">
              <Clapperboard />
              原创作品
            </Link>
          </Button>
          <Button className="justify-start" variant="ghost" asChild>
            <Link href="/account">
              <UserRound />
              {user ? '账户设置' : '登录或注册'}
            </Link>
          </Button>
        </Layout>
      </SheetContent>
    </Sheet>
  );
}

function Preview() {
  const {user} = useSocial();
  return (
    <Dialog>
      <DialogTrigger asChild>
        <Button
          size="sm"
          variant="ghost"
          className="h-11 gap-1.5 rounded-full px-2 text-xs text-muted-foreground"
        >
          <Text className="size-1.5 rounded-full bg-blue-500" />
          本机预览
        </Button>
      </DialogTrigger>
      <DialogContent className="rounded-2xl">
        <DialogTitle>本机预览</DialogTitle>
        <DialogDescription>
          {user
            ? '消息、智能体和个人知识库暂存于此浏览器。'
            : '当前展示示例内容。帖子、互动、消息和笔记只保存在此浏览器，清除站点数据后会丢失。'}{' '}
          消息不会发给他人，助手尚未连接模型。
        </DialogDescription>
        {!user && (
          <Button asChild className="rounded-xl">
            <Link href="/account">
              登录社区
              <ChevronRight />
            </Link>
          </Button>
        )}
      </DialogContent>
    </Dialog>
  );
}

function Pages() {
  const params = useSearchParams();
  const active = socialView(params.get('view'));
  const heading = params.has('post')
    ? '帖子详情'
    : params.has('person')
      ? '个人主页'
      : active === 'home'
        ? 'Apelles'
        : sections[active];
  const {user, go, setComposeOpen} = useSocial();
  const [night, setNight] = useLocalState('night', false);
  const toggle = () => setNight((v) => !v);
  useEffect(() => {
    document.documentElement.classList.toggle('dark', night);
    return () => {
      document.documentElement.classList.remove('dark');
    };
  }, [night]);
  useEffect(() => {
    document.title = socialTitle(active);
  }, [active]);
  const local =
    !user ||
    active === 'agents' ||
    active === 'messages' ||
    active === 'knowledge';
  return (
    <Layout className="social-shell min-h-dvh pb-[calc(64px+env(safe-area-inset-bottom))] md:pb-0">
      <Button
        asChild
        className="sr-only focus-visible:not-sr-only focus-visible:fixed focus-visible:z-50"
      >
        <Layout as="a" href="#main-content">
          跳至正文
        </Layout>
      </Button>
      <Layout
        as="aside"
        flow="stack"
        className="fixed inset-y-0 left-0 z-30 hidden w-20 items-center justify-between overflow-y-auto py-4 md:flex"
      >
        <Button
          variant="ghost"
          aria-label="Apelles 首页"
          size="icon-lg"
          onClick={() => go('home')}
        >
          <Image
            src="/social/apelles.svg"
            width={35}
            height={35}
            alt=""
            className="dark:hue-rotate-180 dark:invert"
          />
        </Button>
        <SectionLinks active={active} mode="rail" />
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              variant="ghost"
              aria-label="更多选项"
              size="icon-lg"
              className="text-muted-foreground"
            >
              <Menu className="size-6" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start" sideOffset={8} className="w-48">
            <AccountActions night={night} toggle={toggle} />
          </DropdownMenuContent>
        </DropdownMenu>
      </Layout>
      <Layout className="fixed inset-x-0 bottom-0 z-30 border-t bg-background/95 pb-[env(safe-area-inset-bottom)] backdrop-blur-md md:hidden">
        <Layout className="flex h-16 items-center justify-center">
          <SectionLinks active={active} mode="mobile" />
        </Layout>
      </Layout>
      <Layout className="mx-auto w-full max-w-[640px] md:w-[calc(100%-10rem)]">
        <Layout
          as="header"
          flow="row"
          className="sticky top-0 z-20 h-14 items-center justify-center bg-background/95 backdrop-blur-xl md:h-16 md:bg-[#fafafa]/95 dark:md:bg-canvas-soft/95"
        >
          <Layout className="absolute left-1 md:hidden">
            <MobileMenu active={active} night={night} toggle={toggle} />
          </Layout>
          <Heading
            level={1}
            className={
              heading === 'Apelles'
                ? 'text-[21px] font-bold tracking-[-0.055em]'
                : 'text-base font-semibold'
            }
          >
            {heading}
          </Heading>
          {local && (
            <Layout className="absolute right-2">
              <Preview />
            </Layout>
          )}
        </Layout>
        <Layout
          as="main"
          id="main-content"
          tabIndex={-1}
          flow="stack"
          className="min-h-[var(--social-height)] min-w-0 bg-background outline-none md:rounded-t-[22px] md:border md:border-b-0 md:shadow-[0_2px_12px_#00000003]"
        >
          {active === 'messages' || active === 'agents' ? (
            <SocialChat view={active} />
          ) : active === 'knowledge' ? (
            <SocialKnowledge />
          ) : (
            <SocialFeed view={active} />
          )}
        </Layout>
      </Layout>
      {!params.has('post') &&
        !params.has('person') &&
        (active === 'home' || active === 'explore' || active === 'profile') && (
          <Button
            aria-label="发布新帖"
            variant="outline"
            className="fixed right-5 bottom-6 z-20 hidden size-14 rounded-2xl bg-background shadow-[0_3px_16px_#0001] md:inline-flex lg:right-8 lg:bottom-8 lg:size-16"
            onClick={() => {
              go('home');
              setComposeOpen(true);
            }}
          >
            <Plus className="size-6" strokeWidth={2.4} />
          </Button>
        )}
    </Layout>
  );
}

export function SocialApp({user}: {user: SessionUser | null}) {
  return (
    <SocialProvider user={user}>
      <Pages />
    </SocialProvider>
  );
}
