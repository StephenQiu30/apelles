import {useEffect, useState} from 'react';
import {Bell, CheckCheck} from 'lucide-react';
import {toast} from 'sonner';
import {cn} from 'cn';
import {Layout} from '@/components/layout/layout';
import {Text} from '@/components/layout/typography';
import {Button} from '@/components/ui/button';
import {Spinner} from '@/components/ui/spinner';
import {useLocalState} from '@/features/social/context';
import {
  communityListMyNotifications,
  communityMarkNotificationRead,
} from '@/services/generated/api/community';
import {ACTIVITY} from './model';
import {Portrait} from './author';
import type {Feed} from './use_feed';

function Dot() {
  return (
    <Text
      role="img"
      aria-label="未读"
      className="size-2 shrink-0 rounded-full bg-blue-600 dark:bg-blue-400"
    />
  );
}
const row =
  'h-auto w-full justify-start gap-3 rounded-none border-b border-border/75 px-4 py-4 text-left whitespace-normal sm:px-6 md:h-auto';

export function Activity({feed}: {feed: Feed}) {
  const [seen, setSeen] = useLocalState<string[]>('seen-activity', []);
  if (feed.live) return <LiveActivity feed={feed} />;
  const notices = ACTIVITY.filter(
    (item) => !item.post || feed.postById.has(item.post),
  );
  return (
    <Layout>
      <Layout
        flow="row"
        className="items-center justify-between border-b px-4 py-1 sm:px-6"
      >
        <Text className="text-sm font-medium">全部</Text>
        <Button
          variant="ghost"
          className="rounded-full text-muted-foreground"
          disabled={notices.every((item) => seen.includes(item.id))}
          onClick={() => setSeen(ACTIVITY.map((item) => item.id))}
        >
          <CheckCheck />
          全部已读
        </Button>
      </Layout>
      {notices.map((item) => {
        const person = feed.person(item.author);
        const post = item.post ? feed.postById.get(item.post) : undefined;
        return (
          <Button
            key={item.id}
            className={row}
            variant="ghost"
            onClick={() => {
              if (!seen.includes(item.id))
                setSeen((items) => [...items, item.id]);
              if (post) feed.openPost(post.id);
              else feed.openPerson(person.handle);
            }}
          >
            <Portrait person={person} />
            <Text className="flex min-w-0 flex-1 flex-col gap-1">
              <Text className="text-[15px]">
                <Text className="font-semibold">{person.name}</Text>{' '}
                {item.label} <Text variant="meta">{item.time}</Text>
              </Text>
              {post && (
                <Text className="truncate font-normal text-muted-foreground">
                  {post.text}
                </Text>
              )}
            </Text>
            {!seen.includes(item.id) && <Dot />}
          </Button>
        );
      })}
    </Layout>
  );
}

function LiveActivity({feed}: {feed: Feed}) {
  const [items, setItems] = useState<Api.Notification[]>();
  const [attempt, setAttempt] = useState(0);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    const signal = new AbortController();
    communityListMyNotifications(
      {page: 1, pageSize: 50},
      {signal: signal.signal},
    )
      .then((response) => {
        if (!signal.signal.aborted) setItems(response.items ?? []);
      })
      .catch(() => {
        if (!signal.signal.aborted) setFailed(true);
      });
    return () => signal.abort();
  }, [attempt]);
  async function open(item: Api.Notification) {
    if (!item.read && item.id) {
      try {
        await communityMarkNotificationRead({id: item.id});
        setItems((current) =>
          current?.map((notice) =>
            notice.id === item.id ? {...notice, read: true} : notice,
          ),
        );
      } catch {
        toast.error('未能标为已读，请稍后重试');
      }
    }
    if (item.targetAccessible === false) {
      toast('内容不可用');
      return;
    }
    if (item.targetType === 'post' && item.targetId)
      feed.openPost(item.targetId);
  }
  if (failed)
    return (
      <Layout className="py-10 text-center">
        <Button
          variant="outline"
          onClick={() => {
            setFailed(false);
            setAttempt((value) => value + 1);
          }}
        >
          重新加载通知
        </Button>
      </Layout>
    );
  if (!items)
    return <Spinner className="mx-auto my-10" aria-label="读取通知" />;
  if (!items.length)
    return (
      <Text as="p" className="py-12 text-center text-sm text-muted-foreground">
        暂无通知
      </Text>
    );
  return (
    <Layout>
      {items.map((item) => (
        <Button
          variant="ghost"
          className={cn(row, 'font-normal')}
          key={item.id}
          onClick={() => open(item)}
        >
          <Bell className="size-5" />
          <Text className="flex min-w-0 flex-1 flex-col gap-1 [overflow-wrap:anywhere]">
            <Text className="font-semibold">{item.title || '通知'}</Text>
            {item.targetAccessible !== false && (
              <Text className="text-muted-foreground">{item.summary}</Text>
            )}
          </Text>
          {!item.read && <Dot />}
        </Button>
      ))}
    </Layout>
  );
}
