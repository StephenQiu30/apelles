import {Search} from 'lucide-react';
import {Layout} from '@/components/layout/layout';
import {Text, Heading} from '@/components/layout/typography';
import {Button} from '@/components/ui/button';
import {
  InputGroup,
  InputGroupAddon,
  InputGroupInput,
} from '@/components/ui/input-group';
import Link from 'next/link';
import {AgentAvatar, AgentMark, agents} from '@/features/social/identity';
import type {Feed} from './use_feed';
import {Portrait, FollowButton} from './author';
import {PostRow} from './post_row';

export function Explore({feed}: {feed: Feed}) {
  const {query, setQuery} = feed;
  const term = query.trim().toLowerCase().replace(/^[@#]/, '');
  const people = feed.people.filter((item) =>
    (item.name + ' ' + item.handle + ' ' + item.bio)
      .toLowerCase()
      .includes(term),
  );
  const assistants = agents.filter((agent) =>
    (agent.handle + ' ' + agent.bio).includes(term),
  );
  const posts = term
    ? feed.posts.filter((post) =>
        (post.text + ' ' + (post.photo?.alt || ''))
          .toLowerCase()
          .includes(term),
      )
    : [];
  return (
    <Layout className="pb-6">
      <Layout className="px-4 py-4 sm:px-6">
        <InputGroup className="rounded-2xl">
          <InputGroupInput
            aria-label="搜索帖子、人物、助手"
            placeholder="搜索帖子、人物、助手"
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
          <InputGroupAddon>
            <Search aria-hidden />
          </InputGroupAddon>
        </InputGroup>
        {!term && !feed.live && (
          <Layout flow="row" className="mt-3 flex-wrap gap-2">
            {['海边', '通勤', '咖啡', '散步'].map((label) => (
              <Button
                key={label}
                variant="secondary"
                size="sm"
                className="rounded-full"
                onClick={() => setQuery(label)}
              >
                #{label}
              </Button>
            ))}
          </Layout>
        )}
      </Layout>
      {people.length > 0 && (
        <Heading level={2} className="px-4 text-sm font-semibold sm:px-6">
          {term ? '人物' : '发现更多人'}
        </Heading>
      )}
      {people.map((person) => (
        <Layout
          key={person.handle}
          flow="row"
          className="items-center gap-3 border-b border-border/70 px-4 py-3 sm:px-6"
        >
          <Button
            variant="ghost"
            className="h-auto min-w-0 flex-1 justify-start gap-3 px-0 text-left hover:bg-transparent md:h-auto"
            onClick={() => feed.openPerson(person.handle)}
          >
            <Portrait person={person} />
            <Text className="flex min-w-0 flex-col gap-1">
              <Text className="truncate text-[15px] font-semibold">
                {person.name}
              </Text>
              <Text className="truncate font-normal text-muted-foreground">
                {person.bio || '@' + person.handle}
              </Text>
            </Text>
          </Button>
          <FollowButton
            active={feed.followed.includes(person.handle)}
            onClick={() => feed.follow(person.handle)}
          />
        </Layout>
      ))}
      {assistants.length > 0 && (
        <Layout className="px-4 pt-4 sm:px-6">
          <Heading level={2} className="mb-2 text-sm font-semibold">
            官方助手
          </Heading>
          {assistants.map((agent) => (
            <Button
              key={agent.handle}
              variant="ghost"
              className="h-auto w-full min-w-0 justify-start gap-3 px-0 py-3 text-left md:h-auto"
              asChild
            >
              <Link href={'/?view=agents&agent=' + agent.handle}>
                <AgentAvatar handle={agent.handle} className="size-10" />
                <Text className="flex min-w-0 flex-col gap-1">
                  <Text className="flex items-center gap-1.5 text-[15px] font-semibold">
                    {agent.name}
                    <AgentMark />
                  </Text>
                  <Text className="truncate font-normal text-muted-foreground">
                    {agent.bio}
                  </Text>
                </Text>
              </Link>
            </Button>
          ))}
        </Layout>
      )}
      {posts.length > 0 && (
        <Heading level={2} className="px-4 pt-4 text-sm font-semibold sm:px-6">
          帖子
        </Heading>
      )}
      {posts.map((post) => (
        <PostRow key={post.id} feed={feed} post={post} />
      ))}
      {!people.length && !assistants.length && !posts.length && (
        <Text
          as="p"
          role="status"
          className="py-16 text-center text-sm text-muted-foreground"
        >
          没有找到相关结果
        </Text>
      )}
    </Layout>
  );
}
