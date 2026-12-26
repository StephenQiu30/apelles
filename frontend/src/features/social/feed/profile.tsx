import {useState} from 'react';
import {AgentMark} from '../identity';
import {Layout} from '@/components/layout/layout';
import {Text, Heading} from '@/components/layout/typography';
import {Button} from '@/components/ui/button';
import {Tabs, TabsContent, TabsList, TabsTrigger} from '@/components/ui/tabs';
import {
  Dialog,
  DialogContent,
  DialogTitle,
  DialogHeader,
  DialogDescription,
} from '@/components/ui/dialog';
import {Input} from '@/components/ui/input';
import {Textarea} from '@/components/ui/textarea';
import type {Feed} from './use_feed';
import type {Person, Post} from './model';
import {Portrait, FollowButton} from './author';
import {PostRow} from './post_row';

function EditProfile({feed, close}: {feed: Feed; close: () => void}) {
  const [name, setName] = useState(feed.self.name);
  const [bio, setBio] = useState(feed.self.bio);
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) close();
      }}
    >
      <DialogContent className="rounded-2xl">
        <DialogHeader>
          <DialogTitle>编辑个人资料</DialogTitle>
          <DialogDescription>更改仅在本机可见。</DialogDescription>
        </DialogHeader>
        <Layout
          as="form"
          flow="stack"
          className="gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            if (
              name.trim() &&
              feed.setProfile({name: name.trim(), bio: bio.trim()})
            )
              close();
          }}
        >
          <Input
            aria-label="昵称"
            placeholder="昵称"
            required
            value={name}
            maxLength={24}
            onChange={(e) => setName(e.target.value)}
          />
          <Textarea
            aria-label="个人简介"
            placeholder="介绍一下自己"
            value={bio}
            maxLength={160}
            onChange={(e) => setBio(e.target.value)}
          />
          <Button
            className="rounded-full"
            disabled={!name.trim()}
            type="submit"
          >
            保存
          </Button>
        </Layout>
      </DialogContent>
    </Dialog>
  );
}

export function Profile({feed, person}: {feed: Feed; person: Person}) {
  const [editing, setEditing] = useState(false);
  const [peopleOpen, setPeopleOpen] = useState(false);
  const own = person.handle === 'me';
  const mine = feed.posts.filter((post) => post.author === person.handle);
  const categories = [
    {label: '帖子', items: mine.filter((item) => !item.parent)},
    {label: '回复', items: mine.filter((item) => item.parent)},
    {label: '媒体', items: mine.filter((item) => item.photo)},
  ];
  if (own && !feed.live)
    categories.push({
      label: '转发',
      items: feed.reposts
        .map((id) => feed.postById.get(id))
        .filter((entry): entry is Post => Boolean(entry)),
    });
  return (
    <Layout>
      <Layout className="space-y-4 px-4 pt-6 pb-4 sm:px-6">
        <Layout flow="row" className="items-center justify-between gap-3">
          <Layout className="min-w-0">
            <Heading
              level={2}
              className="text-2xl font-semibold tracking-tight [overflow-wrap:anywhere]"
            >
              {person.name}
            </Heading>
            {!feed.live && (
              <Text className="mt-1 block text-sm text-muted-foreground">
                @{own ? 'xiaoman' : person.handle}
              </Text>
            )}
          </Layout>
          <Portrait person={person} large />
        </Layout>
        {person.bio && (
          <Text
            as="p"
            className="text-[15px]/6 whitespace-pre-wrap [overflow-wrap:anywhere]"
          >
            {person.bio}
          </Text>
        )}
        {own ? (
          <Layout flow="row" className="flex-wrap items-center gap-3">
            <Button
              variant="outline"
              className="rounded-full"
              onClick={() => (feed.live ? feed.compose() : setEditing(true))}
            >
              {feed.live ? '发布新帖' : '编辑个人资料'}
            </Button>
            <Button
              variant="ghost"
              className="rounded-full text-muted-foreground"
              onClick={() => setPeopleOpen(true)}
            >
              正在关注 {feed.followed.length}
            </Button>
            {feed.hidden.length > 0 && (
              <Button
                variant="ghost"
                className="rounded-full text-muted-foreground"
                onClick={() => feed.setHidden([])}
              >
                恢复隐藏的帖子
              </Button>
            )}
          </Layout>
        ) : (
          <FollowButton
            active={feed.followed.includes(person.handle)}
            onClick={() => feed.follow(person.handle)}
          />
        )}
      </Layout>
      <Tabs defaultValue="帖子" className="gap-0">
        <TabsList
          variant="line"
          className="w-full border-b group-data-horizontal/tabs:h-12"
        >
          {categories.map((group) => (
            <TabsTrigger value={group.label} key={group.label}>
              {group.label}
            </TabsTrigger>
          ))}
        </TabsList>
        {categories.map((group) => (
          <TabsContent key={group.label} value={group.label}>
            {group.items.map((item) => (
              <PostRow key={item.id} feed={feed} post={item} />
            ))}
            {!group.items.length && (
              <Text as="p" className="py-16 text-center text-muted-foreground">
                暂无{group.label}
              </Text>
            )}
          </TabsContent>
        ))}
      </Tabs>
      {editing && <EditProfile feed={feed} close={() => setEditing(false)} />}
      <Dialog open={peopleOpen} onOpenChange={setPeopleOpen}>
        <DialogContent className="max-h-[80dvh] overflow-y-auto rounded-2xl">
          <DialogTitle>正在关注</DialogTitle>
          <DialogDescription className="sr-only">
            在这台设备上关注的人
          </DialogDescription>
          {feed.followed.map((handle) => {
            const followed = feed.person(handle);
            return (
              <Layout flow="row" className="items-center gap-2" key={handle}>
                <Button
                  variant="ghost"
                  className="h-auto min-w-0 flex-1 justify-start gap-2 p-0 md:h-auto"
                  onClick={() => {
                    setPeopleOpen(false);
                    feed.openPerson(handle);
                  }}
                >
                  <Portrait person={followed} />
                  <Text className="truncate">{followed.name}</Text>
                  {followed.official && <AgentMark />}
                </Button>
                <FollowButton active onClick={() => feed.follow(handle)} />
              </Layout>
            );
          })}
          {!feed.followed.length && (
            <Text className="text-muted-foreground">还没有关注的人</Text>
          )}
        </DialogContent>
      </Dialog>
    </Layout>
  );
}
