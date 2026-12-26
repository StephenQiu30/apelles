'use client';

import {Layout} from '@/components/layout/layout';
import {Text} from '@/components/layout/typography';
import {useState, useSyncExternalStore} from 'react';
import Link from 'next/link';
import {usePathname, useRouter} from 'next/navigation';
import {
  BellIcon,
  MegaphoneIcon,
  XIcon,
  ClapperboardIcon,
  GraduationCapIcon,
  LogOutIcon,
  MenuIcon,
  Settings2Icon,
  UserIcon,
} from 'lucide-react';
import {toast} from 'sonner';
import {cn} from 'cn';
import {ApellesLogo} from '@/components/brand/apelles_logo';
import {Avatar, AvatarFallback} from '@/components/ui/avatar';
import {Button} from '@/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import {
  NavigationMenu,
  NavigationMenuItem,
  NavigationMenuLink,
  NavigationMenuList,
} from '@/components/ui/navigation-menu';
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetHeader,
  SheetTitle,
  SheetTrigger,
} from '@/components/ui/sheet';
import {
  canManageCourses,
  getUserInitials,
  isAdmin,
  type SessionUser,
} from '@/lib/auth/roles';
import {buildLoginHref, getErrorMessage} from '@/lib/format';
import {identityLogout} from '@/services/generated/api/sessions';

interface NavbarProps {
  initialUser: SessionUser | null;
}

const PRIMARY_NAV = [
  {
    href: '/',
    label: '首页',
    match: (p: string) => p === '/',
  },
  {
    href: '/incubation#works',
    label: '原创作品',
    match: (p: string) =>
      p === '/incubation' ||
      p === '/incubation#works' ||
      p.startsWith('/works/') ||
      p.startsWith('/ips/'),
  },
  {
    href: '/incubation#production',
    label: '制作拆解',
    match: (p: string) => p === '/incubation#production',
  },
  {
    href: '/community',
    label: '讨论区',
    match: (p: string) =>
      p.startsWith('/community') ||
      (p.startsWith('/topics') && p !== '/topics/services'),
  },
  {
    href: '/courses',
    label: '课程',
    match: (p: string) => p.startsWith('/courses'),
  },
  {
    href: '/topics/services',
    label: '线上服务',
    match: (p: string) => p === '/topics/services',
  },
] as const;

function subscribeToHash(listener: () => void) {
  window.addEventListener('hashchange', listener);
  return () => window.removeEventListener('hashchange', listener);
}

function PrimaryNavigation({
  pathname,
  onNavigate,
}: {
  pathname: string;
  onNavigate?: () => void;
}) {
  const mobile = Boolean(onNavigate);
  const hash = useSyncExternalStore(
    subscribeToHash,
    () => window.location.hash,
    () => '',
  );
  return (
    <NavigationMenu
      viewport={false}
      aria-label={mobile ? '移动主导航' : '主导航'}
      orientation={mobile ? 'vertical' : 'horizontal'}
      className={
        mobile
          ? 'w-full max-w-none flex-none justify-start [&>div]:w-full'
          : 'hidden flex-none justify-start md:flex'
      }
    >
      <NavigationMenuList
        className={
          mobile ? 'w-full flex-col items-stretch gap-1' : 'justify-start gap-1'
        }
      >
        {PRIMARY_NAV.map((item) => {
          const active = item.match(
            pathname === '/incubation' &&
              ['#works', '#production'].includes(hash)
              ? pathname + hash
              : pathname,
          );
          return (
            <NavigationMenuItem key={item.href}>
              <NavigationMenuLink
                asChild
                active={active}
                className={cn(
                  'min-h-11 justify-center',
                  mobile ? 'px-3' : 'px-2 lg:px-3.5',
                )}
              >
                {item.href.includes('#') ? (
                  <Layout
                    as="a"
                    href={item.href}
                    aria-current={active ? 'location' : undefined}
                    onClick={onNavigate}
                  >
                    {item.label}
                  </Layout>
                ) : (
                  <Link
                    href={item.href}
                    aria-current={active ? 'page' : undefined}
                    onNavigate={onNavigate}
                  >
                    {item.label}
                  </Link>
                )}
              </NavigationMenuLink>
            </NavigationMenuItem>
          );
        })}
      </NavigationMenuList>
    </NavigationMenu>
  );
}

export function Navbar({initialUser: user}: NavbarProps) {
  const pathname = usePathname() || '/';
  const router = useRouter();
  const [announcementOpen, setAnnouncementOpen] = useState(true);
  const [mobileOpen, setMobileOpen] = useState(false);
  const [loggingOut, setLoggingOut] = useState(false);

  const adminUser = isAdmin(user);
  const courseManager = canManageCourses(user);
  const hasAnyManageAccess = adminUser || courseManager;

  async function handleLogout() {
    setLoggingOut(true);
    try {
      await identityLogout();
      setMobileOpen(false);
      toast.success('已安全退出登录');
      router.push('/');
      router.refresh();
    } catch (err: unknown) {
      toast.error(getErrorMessage(err, '退出登录失败'));
    } finally {
      setLoggingOut(false);
    }
  }

  return (
    <Layout
      as="header"
      className="sticky top-0 z-40 bg-card/95 backdrop-blur-xs shadow-[0_1px_0_var(--border)]"
    >
      {pathname === '/incubation' && announcementOpen && (
        <Layout className="portal-announcement">
          <Link href="/works/rain-before">
            <MegaphoneIcon size={15} aria-hidden />
            Apelles 原创 IP 孵化中心
            <Text className="hidden sm:inline">
              {' '}
              · 《雨停之前》概念档案开放阅读
            </Text>
            <Text aria-hidden>→</Text>
          </Link>
          <Button
            variant="ghost"
            size="icon"
            type="button"
            onClick={() => setAnnouncementOpen(false)}
            aria-label="关闭公告"
          >
            <XIcon size={16} />
          </Button>
        </Layout>
      )}
      <Layout
        flow="row"
        className="layout-container h-16 items-center gap-4 md:h-[68px] md:gap-6"
      >
        <Link
          href="/"
          aria-label="Apelles 首页"
          className="inline-flex min-h-11 w-fit shrink-0 items-center rounded-md py-1 outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2"
        >
          <ApellesLogo variant="lockup" markSize={28} />
        </Link>

        <PrimaryNavigation pathname={pathname} />

        <Layout flow="row" className="ml-auto items-center gap-2">
          {user ? (
            <>
              <Button
                variant={
                  pathname.startsWith('/notifications') ? 'secondary' : 'ghost'
                }
                size="icon-lg"
                className="hidden md:inline-flex"
                asChild
                aria-label="站内通知"
              >
                <Link href="/notifications">
                  <BellIcon aria-hidden />
                </Link>
              </Button>

              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button
                    variant="ghost"
                    size="icon-lg"
                    className="hidden md:inline-flex"
                    aria-label={`打开 ${user.nickname} 的账号菜单`}
                  >
                    <Avatar className="size-9">
                      <AvatarFallback className="bg-accent text-xs font-medium text-accent-foreground">
                        {getUserInitials(user)}
                      </AvatarFallback>
                    </Avatar>
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="w-56">
                  <DropdownMenuLabel className="flex flex-col gap-0.5 py-2">
                    <Text className="truncate text-sm font-medium text-foreground">
                      {user.nickname}
                    </Text>
                    <Text className="truncate text-xs font-normal text-muted-foreground">
                      {user.email}
                    </Text>
                  </DropdownMenuLabel>
                  <DropdownMenuGroup>
                    <DropdownMenuItem asChild>
                      <Link href="/account">
                        <UserIcon />
                        本人账号与安全
                      </Link>
                    </DropdownMenuItem>
                    <DropdownMenuItem asChild>
                      <Link href="/dashboard">
                        <ClapperboardIcon aria-hidden />
                        制作工作台
                      </Link>
                    </DropdownMenuItem>
                    <DropdownMenuItem asChild>
                      <Link href="/learning">
                        <GraduationCapIcon aria-hidden />
                        我的学习
                      </Link>
                    </DropdownMenuItem>
                  </DropdownMenuGroup>

                  {hasAnyManageAccess ? (
                    <>
                      <DropdownMenuSeparator />
                      <DropdownMenuLabel>管理工作台</DropdownMenuLabel>
                      <DropdownMenuGroup>
                        {courseManager ? (
                          <DropdownMenuItem asChild>
                            <Link href="/manage/courses">
                              <Settings2Icon />
                              课程管理
                            </Link>
                          </DropdownMenuItem>
                        ) : null}
                        {adminUser ? (
                          <>
                            <DropdownMenuItem asChild>
                              <Link href="/manage/accounts">账号管理</Link>
                            </DropdownMenuItem>
                            <DropdownMenuItem asChild>
                              <Link href="/manage/reports">内容举报</Link>
                            </DropdownMenuItem>
                            <DropdownMenuItem asChild>
                              <Link href="/manage/ai-usage">模型用量</Link>
                            </DropdownMenuItem>
                          </>
                        ) : null}
                      </DropdownMenuGroup>
                    </>
                  ) : null}

                  <DropdownMenuSeparator />
                  <DropdownMenuGroup>
                    <DropdownMenuItem
                      disabled={loggingOut}
                      onSelect={(e) => {
                        e.preventDefault();
                        void handleLogout();
                      }}
                    >
                      <LogOutIcon />
                      {loggingOut ? '正在退出…' : '退出登录'}
                    </DropdownMenuItem>
                  </DropdownMenuGroup>
                </DropdownMenuContent>
              </DropdownMenu>
            </>
          ) : (
            <Layout className="hidden items-center gap-2 md:flex">
              <Button variant="ghost" size="lg" asChild>
                <Link href={buildLoginHref(pathname)}>登录</Link>
              </Button>
              <Button variant="default" size="lg" asChild>
                <Link href="/dashboard">制作工作台</Link>
              </Button>
            </Layout>
          )}

          <Sheet open={mobileOpen} onOpenChange={setMobileOpen}>
            <SheetTrigger asChild>
              <Button
                variant="ghost"
                size="icon"
                className="md:hidden"
                aria-label="打开导航菜单"
              >
                <MenuIcon aria-hidden />
              </Button>
            </SheetTrigger>
            <SheetContent
              side="left"
              className="w-80 overflow-y-auto overscroll-contain pb-4"
            >
              <SheetHeader>
                <SheetTitle>
                  <ApellesLogo variant="lockup" markSize={24} />
                </SheetTitle>
              </SheetHeader>
              <Layout flow="stack" className="gap-1 px-4">
                <PrimaryNavigation
                  pathname={pathname}
                  onNavigate={() => setMobileOpen(false)}
                />
                {user ? (
                  <>
                    <Layout className="mt-4 px-3 text-xs font-medium text-muted-foreground">
                      个人空间
                    </Layout>
                    <SheetClose asChild>
                      <Button
                        asChild
                        variant="ghost"
                        className="min-h-11 justify-start"
                      >
                        <Link href="/account">本人账号</Link>
                      </Button>
                    </SheetClose>
                    <SheetClose asChild>
                      <Button
                        asChild
                        variant="ghost"
                        className="min-h-11 justify-start"
                      >
                        <Link href="/dashboard">制作工作台</Link>
                      </Button>
                    </SheetClose>
                    <SheetClose asChild>
                      <Button
                        asChild
                        variant="ghost"
                        className="min-h-11 justify-start"
                      >
                        <Link href="/notifications">站内通知</Link>
                      </Button>
                    </SheetClose>
                    <SheetClose asChild>
                      <Button
                        asChild
                        variant="ghost"
                        className="min-h-11 justify-start"
                      >
                        <Link href="/learning">我的学习</Link>
                      </Button>
                    </SheetClose>
                    {hasAnyManageAccess ? (
                      <>
                        <Layout className="mt-4 px-3 text-xs font-medium text-muted-foreground">
                          管理工作台
                        </Layout>
                        {courseManager ? (
                          <SheetClose asChild>
                            <Button
                              asChild
                              variant="ghost"
                              className="min-h-11 justify-start"
                            >
                              <Link href="/manage/courses">课程管理</Link>
                            </Button>
                          </SheetClose>
                        ) : null}
                        {adminUser ? (
                          <>
                            <SheetClose asChild>
                              <Button
                                asChild
                                variant="ghost"
                                className="min-h-11 justify-start"
                              >
                                <Link href="/manage/accounts">账号管理</Link>
                              </Button>
                            </SheetClose>
                            <SheetClose asChild>
                              <Button
                                asChild
                                variant="ghost"
                                className="min-h-11 justify-start"
                              >
                                <Link href="/manage/reports">内容举报</Link>
                              </Button>
                            </SheetClose>
                            <SheetClose asChild>
                              <Button
                                asChild
                                variant="ghost"
                                className="min-h-11 justify-start"
                              >
                                <Link href="/manage/ai-usage">模型用量</Link>
                              </Button>
                            </SheetClose>
                          </>
                        ) : null}
                      </>
                    ) : null}
                    <Layout className="mt-4 px-3">
                      <Button
                        variant="secondary"
                        className="w-full"
                        disabled={loggingOut}
                        onClick={() => void handleLogout()}
                      >
                        {loggingOut ? '正在退出…' : '退出登录'}
                      </Button>
                    </Layout>
                  </>
                ) : (
                  <Layout flow="stack" className="mt-4 gap-2 px-3">
                    <SheetClose asChild>
                      <Button asChild className="w-full">
                        <Link href={buildLoginHref(pathname)}>登录账号</Link>
                      </Button>
                    </SheetClose>
                    <SheetClose asChild>
                      <Button variant="secondary" asChild className="w-full">
                        <Link href="/dashboard">制作工作台</Link>
                      </Button>
                    </SheetClose>
                  </Layout>
                )}
              </Layout>
            </SheetContent>
          </Sheet>
        </Layout>
      </Layout>
    </Layout>
  );
}
