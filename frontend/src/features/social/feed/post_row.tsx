import Image from 'next/image';
import Link from 'next/link';
import {cn} from 'cn';
import {
  Bookmark,
  BookmarkCheck,
  Check,
  Ellipsis,
  EyeOff,
  Flag,
  Heart,
  Link2,
  MessageCircle,
  Plus,
  Quote,
  Repeat2,
  Send,
  Sparkles,
  Trash2,
  UserMinus,
  UserPlus,
} from 'lucide-react';
import {toast} from 'sonner';
import {Layout} from '@/components/layout/layout';
import {Text} from '@/components/layout/typography';
import {Button} from '@/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import {useSocial} from '@/features/social/context';
import {agents, AgentMark} from '@/features/social/identity';
import type {Post} from './model';
import {Portrait} from './author';
import type {Feed} from './use_feed';

interface PostProps {
  feed: Feed;
  post: Post;
  connect?: boolean;
  detail?: boolean;
}
const actionStyle =
  'h-11 min-w-11 justify-center gap-1.5 rounded-full px-2 text-[13px] font-normal tabular-nums md:h-11';

function PostActions({feed, post}: PostProps) {
  const {share} = useSocial();
  const liked = feed.likes.includes(post.id);
  const reposted = feed.reposts.includes(post.id);
  const likes = (post.likes ?? 0) + Number(!feed.live && liked);
  const replies = feed.posts.filter((entry) => entry.parent === post.id).length;
  const reposts = (post.reposts ?? 0) + Number(reposted);
  async function copy() {
    try {
      const material = feed.material(post);
      await navigator.clipboard.writeText(
        new URL(material.url ?? '/', location.origin).href,
      );
      toast(feed.live ? '链接已复制' : '链接已复制，仅在本机可用');
    } catch {
      toast.error('复制失败，请允许剪贴板访问');
    }
  }
  return (
    <Layout
      flow="row"
      className="-ml-2.5 mt-1.5 flex-wrap items-center gap-x-0.5 text-foreground sm:gap-x-1"
    >
      <Button
        variant="ghost"
        className={actionStyle}
        aria-label={liked ? '取消喜欢' : '喜欢'}
        aria-pressed={liked}
        disabled={feed.pending.includes(post.id)}
        onClick={() => feed.like(post)}
      >
        <Heart
          strokeWidth={1.8}
          className={cn('size-[19px]', liked && 'fill-current')}
        />
        {likes || null}
      </Button>
      <Button
        variant="ghost"
        className={actionStyle}
        aria-label="回复"
        onClick={() => feed.compose({kind: 'reply', post})}
      >
        <MessageCircle strokeWidth={1.8} className="size-[19px] -scale-x-100" />
        {replies || null}
      </Button>
      {!feed.live && (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              variant="ghost"
              className={actionStyle}
              aria-label="转发或引用"
            >
              <Repeat2
                strokeWidth={1.85}
                className={cn(
                  'size-[21px]',
                  reposted && 'text-blue-600 dark:text-blue-400',
                )}
              />
              {reposts || null}
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent>
            <DropdownMenuItem onSelect={() => feed.repost(post.id)}>
              {reposted ? <Check /> : <Repeat2 />}
              {reposted ? '取消转发' : '转发'}
            </DropdownMenuItem>
            <DropdownMenuItem
              onSelect={() => feed.compose({kind: 'quote', post})}
            >
              <Quote />
              引用
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      )}
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" className={actionStyle} aria-label="分享">
            <Send strokeWidth={1.8} className="size-[18px]" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem onSelect={() => share(feed.material(post))}>
            <Send />
            发给朋友
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={copy}>
            <Link2 />
            复制链接
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </Layout>
  );
}

function PostMenu({feed, post}: PostProps) {
  const {
    ask,
    bookmarkIds,
    setBookmark,
    bookmarksLoading,
    bookmarksFailed,
    retryBookmarks,
  } = useSocial();
  const material = feed.material(post);
  const saved = bookmarkIds.has(material.id);
  const following = feed.followed.includes(post.author);
  const mine = post.author === 'me';
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="ghost"
          size="icon-lg"
          aria-label="更多操作"
          className="absolute -top-2.5 -right-3 rounded-full text-muted-foreground hover:text-foreground"
        >
          <Ellipsis className="size-5" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="min-w-44">
        {!mine && (
          <DropdownMenuItem onSelect={() => feed.follow(post.author)}>
            {following ? <UserMinus /> : <UserPlus />}
            {following ? '取消关注' : '关注'}
            {feed.live ? '（本机）' : ''}
          </DropdownMenuItem>
        )}
        {(!feed.live || !post.parent) && (
          <DropdownMenuItem
            disabled={bookmarksLoading}
            onSelect={async () => {
              if (bookmarksFailed) {
                retryBookmarks();
                return;
              }
              if (await setBookmark(material, !saved))
                toast(saved ? '已取消收藏' : '已收藏到知识库');
            }}
          >
            {saved ? <BookmarkCheck /> : <Bookmark />}
            {bookmarksFailed ? '重试读取收藏' : saved ? '取消收藏' : '收藏'}
          </DropdownMenuItem>
        )}
        <DropdownMenuItem onSelect={() => ask(material)}>
          <Sparkles />
          私下问助手
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        {mine ? (
          <DropdownMenuItem
            variant="destructive"
            onSelect={() => feed.setDeleting(post)}
          >
            <Trash2 />
            删除
          </DropdownMenuItem>
        ) : (
          <DropdownMenuItem onSelect={() => feed.hide(post.id)}>
            <EyeOff />
            隐藏帖子
          </DropdownMenuItem>
        )}
        {!mine && feed.live && (
          <DropdownMenuItem onSelect={() => feed.setReporting(post)}>
            <Flag />
            举报
          </DropdownMenuItem>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function PostBody({feed, post, detail}: PostProps) {
  const parts = post.text.split(/(@[a-z][a-z0-9_]*)/gi);
  return (
    <Text
      as="p"
      className={cn(
        'whitespace-pre-wrap [overflow-wrap:anywhere]',
        detail ? 'text-base/7' : 'line-clamp-6 text-[15px]/[1.6]',
      )}
    >
      {parts.map((part, index) => {
        if (!part.trim()) return part;
        const mention =
          index % 2 === 1 && !/[a-z0-9_@]$/i.test(parts[index - 1]);
        const agent =
          mention &&
          agents.find((item) => item.handle === part.slice(1).toLowerCase());
        if (agent)
          return (
            <Link
              key={index}
              href={'/?view=agents&agent=' + agent.handle}
              className="text-blue-600 underline-offset-4 hover:underline dark:text-blue-400"
            >
              {part}
            </Link>
          );
        return detail ? (
          part
        ) : (
          <Link
            key={index}
            href={'/?post=post-' + encodeURIComponent(post.id)}
            prefetch={false}
            onNavigate={(event) => {
              event.preventDefault();
              feed.openPost(post.id);
            }}
          >
            {part}
          </Link>
        );
      })}
    </Text>
  );
}

export function PostRow({feed, post, connect, detail}: PostProps) {
  const person = feed.person(post.author);
  const following = feed.followed.includes(person.handle);
  const quote = post.quote ? feed.postById.get(post.quote) : null;
  return (
    <Layout
      as="article"
      aria-label={person.name + '的帖子'}
      flow="row"
      className={cn(
        'gap-2.5 px-3.5 pt-4.5 sm:gap-3 sm:px-6',
        !connect && 'border-b border-border/75 pb-1.5',
      )}
    >
      <Layout flow="stack" className="relative items-center">
        <Button
          onClick={() => feed.openPerson(person.handle)}
          variant="ghost"
          size="icon-lg"
          className="-mt-0.5 rounded-full"
          aria-label={'查看' + person.name + '的主页'}
        >
          <Portrait person={person} />
        </Button>
        {!following && person.handle !== 'me' && (
          <Button
            aria-label={'关注' + person.name}
            size="icon-xs"
            onClick={() => feed.follow(person.handle)}
            className="absolute top-[23px] -right-px size-5 rounded-full border-2 border-background after:absolute after:inset-0 after:-right-2 after:-bottom-2"
          >
            <Plus strokeWidth={3} className="size-3" />
          </Button>
        )}
        {connect && (
          <Layout
            aria-hidden
            className="mt-2 -mb-3 w-0.5 flex-1 rounded-full bg-border"
          />
        )}
      </Layout>
      <Layout className="min-w-0 flex-1">
        <Layout flow="row" className="relative min-h-6 items-center gap-2 pr-8">
          <Button
            variant="ghost"
            className="h-auto min-w-0 shrink rounded-sm px-0 text-[15px]/6 font-semibold underline-offset-4 hover:bg-transparent hover:underline md:h-auto"
            onClick={() => feed.openPerson(person.handle)}
          >
            <Text className="truncate">{person.name}</Text>
            {person.official && <AgentMark />}
          </Button>
          {detail || post.text ? (
            <Text className="shrink-0 text-sm text-muted-foreground">
              {post.time}
            </Text>
          ) : (
            <Button
              variant="ghost"
              className="h-auto px-0 font-normal text-muted-foreground underline-offset-4 hover:bg-transparent hover:underline md:h-auto"
              onClick={() => feed.openPost(post.id)}
            >
              {post.time}
            </Button>
          )}
          <PostMenu feed={feed} post={post} />
        </Layout>
        {post.text && <PostBody feed={feed} post={post} detail={detail} />}
        {post.photo && (
          <Button
            variant="ghost"
            className="mt-2.5 block h-auto w-full overflow-hidden rounded-[14px] border-border/40 p-0 md:h-auto"
            onClick={() => feed.setPreview(post.photo)}
            aria-label="查看大图"
          >
            <Image
              src={post.photo.src}
              alt={post.photo.alt}
              width={960}
              height={640}
              unoptimized
              className="aspect-3/2 h-auto w-full object-cover"
              loading={post.id === 'coast' ? 'eager' : 'lazy'}
            />
          </Button>
        )}
        {post.quote && (
          <Button
            variant="outline"
            className="mt-2 block h-auto w-full rounded-2xl p-3 text-left font-normal whitespace-normal md:h-auto"
            disabled={!quote}
            onClick={() => quote && feed.openPost(quote.id)}
          >
            {quote ? (
              <>
                <Text className="font-semibold">
                  {feed.person(quote.author).name}
                </Text>
                <Text className="mt-1 line-clamp-3 text-sm/6 [overflow-wrap:anywhere]">
                  {quote.text || quote.photo?.alt}
                </Text>
              </>
            ) : (
              '原帖不可见'
            )}
          </Button>
        )}
        <PostActions feed={feed} post={post} />
      </Layout>
    </Layout>
  );
}
