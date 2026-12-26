'use client';

import {Fragment, useState} from 'react';
import Image from 'next/image';
import {ArrowLeft} from 'lucide-react';
import {Layout} from '@/components/layout/layout';
import {Text} from '@/components/layout/typography';
import {Button} from '@/components/ui/button';
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogCancel,
  AlertDialogAction,
} from '@/components/ui/alert-dialog';
import {
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
} from '@/components/ui/dialog';
import {Tabs, TabsContent, TabsList, TabsTrigger} from '@/components/ui/tabs';
import {Spinner} from '@/components/ui/spinner';
import {useSocial} from '@/features/social/context';
import {Portrait} from './author';
import {Activity} from './activity';
import {Composer} from './composer';
import {Explore} from './discover';
import {Profile} from './profile';
import {PostRow} from './post_row';
import {ReportDialog} from './report_dialog';
import {useFeed, type Feed} from './use_feed';
import type {Post} from './model';

type FeedView = 'home' | 'explore' | 'profile' | 'activity';

function Prompt({feed, reply}: {feed: Feed; reply?: Post}) {
  const compose = () =>
    feed.compose(reply ? {kind: 'reply', post: reply} : undefined);
  return (
    <Layout
      flow="row"
      className="items-center gap-2 border-b border-border/80 px-4 py-3.5 sm:gap-3 sm:px-6 sm:py-4"
    >
      <Button
        variant="ghost"
        size="icon-lg"
        aria-label="我的主页"
        className="rounded-full"
        onClick={() => feed.openPerson('me')}
      >
        <Portrait person={feed.self} />
      </Button>
      <Button
        variant="ghost"
        className="min-w-0 flex-1 justify-start px-0 text-[15px] font-normal text-muted-foreground hover:bg-transparent"
        onClick={compose}
      >
        <Text className="truncate">
          {reply ? '写下回复…' : '分享你的想法…'}
        </Text>
      </Button>
      <Button
        className="h-10 rounded-full px-5 font-semibold md:h-9"
        variant="outline"
        onClick={compose}
      >
        {reply ? '回复' : '发布'}
      </Button>
    </Layout>
  );
}

function Thread({feed, entry}: {feed: Feed; entry: Post}) {
  const parent = entry.parent ? feed.postById.get(entry.parent) : null;
  const replies = feed.posts.filter((post) => post.parent === entry.id);
  return (
    <Layout>
      {parent && <PostRow post={parent} feed={feed} connect />}
      {entry.parent && !parent && (
        <Text as="p" className="px-5 py-2 text-sm text-muted-foreground">
          原帖不可见
        </Text>
      )}
      <PostRow post={entry} feed={feed} detail />
      <Prompt feed={feed} reply={entry} />
      {replies.map((reply) => {
        const answer = feed.posts.find(
          (post) =>
            post.parent === reply.id && feed.person(post.author).official,
        );
        return (
          <Fragment key={reply.id}>
            <PostRow feed={feed} post={reply} connect={Boolean(answer)} />
            {answer && <PostRow feed={feed} post={answer} />}
          </Fragment>
        );
      })}
    </Layout>
  );
}

function Screen({
  feed,
  view,
  tab,
  onTab,
}: {
  feed: Feed;
  view: FeedView;
  tab: string;
  onTab: (next: string) => void;
}) {
  const {go} = useSocial();
  if (view === 'activity' && !feed.activePost && !feed.activePerson)
    return <Activity feed={feed} />;
  if (feed.loading)
    return <Spinner className="mx-auto my-12" aria-label="加载帖子" />;
  if (feed.error)
    return (
      <Layout flow="stack" className="items-center gap-3 py-12">
        <Text role="alert" className="text-sm">
          {feed.error}
        </Text>
        <Button variant="outline" onClick={() => feed.retry()}>
          重试
        </Button>
      </Layout>
    );
  if (feed.activePost || feed.activePerson) {
    const post = feed.activePost && feed.postById.get(feed.activePost);
    const person = feed.activePerson && feed.personById.get(feed.activePerson);
    return (
      <Layout>
        <Layout className="border-b px-2 py-1">
          <Button
            variant="ghost"
            className="rounded-full"
            onClick={() => feed.back()}
          >
            <ArrowLeft />
            返回
          </Button>
        </Layout>
        {post ? (
          <Thread feed={feed} entry={post} />
        ) : person ? (
          <Profile key={person.handle} person={person} feed={feed} />
        ) : (
          <Text
            as="p"
            className="py-16 text-center text-sm text-muted-foreground"
          >
            此内容已不可用
          </Text>
        )}
      </Layout>
    );
  }
  if (view === 'profile') return <Profile feed={feed} person={feed.self} />;
  if (view === 'explore') return <Explore feed={feed} />;
  const posts = feed.posts.filter((post) => !post.parent);
  const following = feed.posts.filter(
    (post) =>
      feed.followed.includes(post.author) &&
      (!post.parent || feed.person(post.author).official),
  );
  return (
    <Tabs value={tab} onValueChange={onTab} className="gap-0">
      <TabsList
        variant="line"
        className="w-full gap-0 border-b px-0 group-data-horizontal/tabs:h-13"
        aria-label="首页内容"
      >
        {['推荐', '关注'].map((label) => (
          <TabsTrigger
            key={label}
            value={label}
            className="cursor-pointer text-[15px] data-active:font-semibold"
          >
            {label}
          </TabsTrigger>
        ))}
      </TabsList>
      {['推荐', '关注'].map((label) => {
        const items = label === '推荐' ? posts : following;
        return (
          <TabsContent key={label} value={label}>
            <Prompt feed={feed} />
            {items.map((post) => (
              <PostRow key={post.id} feed={feed} post={post} />
            ))}
            {label === '推荐' && feed.live && feed.hasMore && (
              <Layout className="py-5 text-center">
                <Button
                  disabled={feed.loadingMore}
                  variant="outline"
                  className="rounded-full"
                  onClick={() => feed.loadMore()}
                >
                  {feed.loadingMore ? '正在加载…' : '加载更多'}
                </Button>
              </Layout>
            )}
            {!items.length && (
              <Layout
                flow="stack"
                className="items-center gap-4 px-4 py-14 text-muted-foreground"
              >
                <Text as="p">
                  {label === '关注' ? '还没有关注的人发布帖子' : '暂时没有帖子'}
                </Text>
                {label === '关注' && (
                  <Button
                    variant="outline"
                    className="rounded-full"
                    onClick={() => go('explore')}
                  >
                    探索更多人
                  </Button>
                )}
              </Layout>
            )}
          </TabsContent>
        );
      })}
    </Tabs>
  );
}

export function SocialFeed({view}: {view: FeedView}) {
  const feed = useFeed();
  const {composeOpen, setComposeOpen} = useSocial();
  const [tab, setTab] = useState('推荐');
  const {deleting, target, preview} = feed;
  return (
    <Layout>
      <Screen view={view} feed={feed} tab={tab} onTab={setTab} />
      {feed.live && feed.reporting && feed.reporting.author !== 'me' && (
        <ReportDialog
          post={feed.reporting}
          close={() => feed.setReporting(undefined)}
        />
      )}
      {composeOpen && (
        <Composer
          live={feed.live}
          self={feed.self}
          target={target}
          author={target && feed.person(target.post.author)}
          onClose={() => {
            setComposeOpen(false);
            feed.setTarget(undefined);
          }}
          onPublish={async (post) => {
            await feed.publish(post);
            if (!post.parent) setTab('推荐');
          }}
        />
      )}
      <Dialog
        open={Boolean(preview)}
        onOpenChange={(open) => {
          if (!open) feed.setPreview(undefined);
        }}
      >
        <DialogContent className="max-h-[90dvh] rounded-2xl p-3 pt-14 sm:max-w-4xl">
          <DialogTitle className="sr-only">图片预览</DialogTitle>
          <DialogDescription className="sr-only">
            {preview?.alt}
          </DialogDescription>
          {preview && (
            <Image
              width={1200}
              height={800}
              src={preview.src}
              unoptimized
              alt={preview.alt}
              className="max-h-[72dvh] w-full rounded-xl object-contain"
            />
          )}
        </DialogContent>
      </Dialog>
      <AlertDialog
        open={Boolean(deleting)}
        onOpenChange={(open) => {
          if (!open) feed.setDeleting(undefined);
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              删除这条{deleting?.parent ? '回复' : '帖子'}？
            </AlertDialogTitle>
            <AlertDialogDescription>删除后无法恢复。</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>取消</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                if (deleting) void feed.remove(deleting);
              }}
            >
              删除
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Layout>
  );
}
