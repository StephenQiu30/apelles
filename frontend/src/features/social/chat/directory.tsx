import {useState} from 'react';
import Link from 'next/link';
import {useSearchParams} from 'next/navigation';
import {ArrowLeft, ArrowUpRight, MessageCircle, Search} from 'lucide-react';
import {Layout} from '@/components/layout/layout';
import {Heading, Text} from '@/components/layout/typography';
import {Button} from '@/components/ui/button';
import {
  InputGroup,
  InputGroupAddon,
  InputGroupInput,
} from '@/components/ui/input-group';
import {Item, ItemActions, ItemContent, ItemGroup} from '@/components/ui/item';
import {Separator} from '@/components/ui/separator';
import {useLocalState, useSocial} from '@/features/social/context';
import {AgentAvatar, AgentMark, agents, type Agent} from '../identity';

import {INITIAL_POSTS, type Post} from '../feed/model';

function PublicReplies({profile}: {profile: Agent}) {
  const {user} = useSocial();
  const [posts] = useLocalState<Post[]>('posts', INITIAL_POSTS);
  const [hidden] = useLocalState<string[]>('hidden', []);
  const replies = user
    ? []
    : posts.filter(
        (item) =>
          item.author === profile.handle &&
          item.parent &&
          !hidden.includes(item.id),
      );
  if (!replies.length)
    return (
      <Text as="p" className="py-6 text-center text-sm text-muted-foreground">
        暂无公开回复
      </Text>
    );
  return replies.map((item) => (
    <Link
      key={item.id}
      href={'/?post=post-' + encodeURIComponent(item.id)}
      className="block space-y-2 rounded-lg outline-offset-4"
    >
      <Text as="p" className="text-[15px]/6">
        {item.text}
      </Text>
      <Text variant="meta">示例回复 · 查看讨论</Text>
    </Link>
  ));
}

export function AgentDirectory({
  onChat,
}: {
  onChat: (agent: Agent, draft?: string) => void;
}) {
  const {go} = useSocial();
  const params = useSearchParams();
  const profile = agents.find((agent) => agent.handle === params.get('agent'));
  const [search, setSearch] = useState('');
  const [following, setFollowing] = useLocalState<string[]>(
    'followed-agents',
    [],
  );
  function followButton(agent: Agent) {
    const active = following.includes(agent.handle);
    return (
      <Button
        variant={active ? 'outline' : 'default'}
        aria-pressed={active}
        className="min-w-20 rounded-full"
        onClick={() =>
          setFollowing((current) =>
            current.includes(agent.handle)
              ? current.filter((value) => value !== agent.handle)
              : [...current, agent.handle],
          )
        }
      >
        {active ? '已关注' : '关注'}
        <Text className="sr-only">{agent.name}</Text>
      </Button>
    );
  }
  if (profile) {
    return (
      <Layout flow="stack" className="gap-5 px-4 py-4 sm:px-6">
        <Button
          variant="ghost"
          className="-ml-3 w-fit rounded-full text-muted-foreground"
          onClick={() => go('agents')}
        >
          <ArrowLeft aria-hidden />
          全部助手
        </Button>
        <Layout flow="row" className="items-center justify-between gap-4">
          <Layout>
            <Heading
              level={2}
              className="flex items-center gap-2 text-2xl font-semibold tracking-tight"
            >
              {profile.name}
              <AgentMark />
            </Heading>
            <Text className="text-sm text-muted-foreground">
              @{profile.handle} · 官方助手
            </Text>
          </Layout>
          <AgentAvatar handle={profile.handle} className="size-16" />
        </Layout>
        <Text as="p" className="text-[15px]">
          {profile.bio}
        </Text>
        <Layout flow="row" className="gap-2">
          {followButton(profile)}
          <Button
            className="flex-1 rounded-full"
            variant="outline"
            onClick={() => onChat(profile)}
          >
            <MessageCircle aria-hidden /> 发消息
          </Button>
        </Layout>
        <Separator />
        <Layout flow="stack" className="gap-2">
          <Heading level={3} className="text-sm font-semibold">
            试着问
          </Heading>
          <Button
            variant="ghost"
            className="-mx-2 h-auto min-h-11 justify-between rounded-xl px-2 text-left font-normal whitespace-normal md:h-auto"
            onClick={() => onChat(profile, profile.prompt)}
          >
            {profile.prompt}
            <ArrowUpRight aria-hidden className="text-muted-foreground" />
          </Button>
        </Layout>
        <Separator />
        <Heading level={3} className="text-sm font-semibold">
          公开回复
        </Heading>
        <PublicReplies profile={profile} />
      </Layout>
    );
  }
  const matches = agents.filter((agent) =>
    ('@' + agent.handle + ' ' + agent.bio).includes(
      search.trim().toLowerCase(),
    ),
  );
  return (
    <Layout>
      <Layout className="px-4 py-4 sm:px-6">
        <InputGroup className="rounded-2xl">
          <InputGroupInput
            type="search"
            aria-label="搜索官方助手"
            placeholder="搜索官方助手"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
          <InputGroupAddon>
            <Search aria-hidden />
          </InputGroupAddon>
        </InputGroup>
      </Layout>
      <Heading level={2} className="px-5 py-1 text-sm font-semibold sm:px-6">
        官方助手
      </Heading>
      <ItemGroup className="gap-0 divide-y divide-border/70">
        {matches.map((agent) => (
          <Item
            key={agent.handle}
            role="listitem"
            className="flex-nowrap gap-2 rounded-none border-0 px-4 py-4 sm:px-6"
          >
            <ItemContent className="min-w-0">
              <Button
                variant="ghost"
                className="-mx-1 h-auto justify-start gap-3 rounded-xl px-1 py-0.5 text-left whitespace-normal hover:bg-transparent md:h-auto"
                asChild
              >
                <Link href={'/?view=agents&agent=' + agent.handle}>
                  <AgentAvatar handle={agent.handle} />
                  <Text className="flex min-w-0 flex-col gap-1">
                    <Text className="flex items-center gap-1.5 text-[15px] font-semibold">
                      {agent.name}
                      <AgentMark />
                    </Text>
                    <Text className="text-sm leading-5 font-normal text-muted-foreground">
                      {agent.bio}
                    </Text>
                  </Text>
                </Link>
              </Button>
            </ItemContent>
            <ItemActions>
              <Button
                variant="ghost"
                size="icon-lg"
                className="rounded-full"
                aria-label={'私聊 ' + agent.name}
                onClick={() => onChat(agent)}
              >
                <MessageCircle
                  aria-hidden
                  className="size-5"
                  strokeWidth={1.7}
                />
              </Button>
              <Layout className="hidden min-[410px]:block">
                {followButton(agent)}
              </Layout>
            </ItemActions>
          </Item>
        ))}
      </ItemGroup>
      {!matches.length && (
        <Text
          role="status"
          as="p"
          className="py-12 text-center text-sm text-muted-foreground"
        >
          没有找到相关助手
        </Text>
      )}
    </Layout>
  );
}
