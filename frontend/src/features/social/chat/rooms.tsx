import {useState} from 'react';
import {Search, SquarePen} from 'lucide-react';
import {Layout} from '@/components/layout/layout';
import {Heading, Text} from '@/components/layout/typography';
import {Button} from '@/components/ui/button';
import {Checkbox} from '@/components/ui/checkbox';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog';
import {Input} from '@/components/ui/input';
import {
  InputGroup,
  InputGroupAddon,
  InputGroupInput,
} from '@/components/ui/input-group';
import {Item, ItemGroup} from '@/components/ui/item';
import {Label} from '@/components/ui/label';
import type {Material} from '@/features/social/context';
import {
  AgentMark,
  RoomAvatar,
  agents,
  people,
  findAgent,
  type Room,
} from '../identity';

import type {Choice} from './comparison';

export interface LocalMessage {
  choice?: Choice;
  id: string;
  text: string;
  at: number;
  references: Array<{
    key: string;
    url?: string;
    sourceId?: string;
    excerpt?: Material['excerpt'];
  }>;
  replyTo?: string;
}

export type History = Record<string, LocalMessage[]>;

const contacts: Room[] = people.map(({handle: id, name}) => ({id, name}));
const assistants: Room[] = agents.map(({handle: id, name}) => ({id, name}));
const photoGroup: Room = {
  id: 'photo-group',
  name: '周末摄影小组',
  members: ['linyi', 'luye', 'apelles'],
};

function CreateChat({
  openRoom,
  createRoom,
}: {
  openRoom: (room: Room) => void;
  createRoom: (room: Room) => boolean;
}) {
  const [open, setOpen] = useState(false);
  const [selected, setSelected] = useState<Room[]>([]);
  const [groupName, setGroupName] = useState('');
  const multi = selected.length > 1;
  function start() {
    if (!selected.length) return;
    if (multi) {
      const next: Room = {
        id: crypto.randomUUID(),
        name: groupName.trim() || selected.map((r) => r.name).join('、'),
        members: selected.map((r) => r.id),
      };
      if (!createRoom(next)) return;
      openRoom(next);
    } else openRoom(selected[0]);
    setOpen(false);
  }
  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        setSelected([]);
        setGroupName('');
      }}
    >
      <DialogTrigger asChild>
        <Button
          variant="ghost"
          size="icon-lg"
          className="rounded-full"
          aria-label="新建会话"
        >
          <SquarePen aria-hidden className="size-5" />
        </Button>
      </DialogTrigger>
      <DialogContent className="max-h-[90dvh] grid-rows-[auto_auto_minmax(0,1fr)_auto] overflow-hidden rounded-2xl">
        <DialogHeader>
          <DialogTitle>新建会话</DialogTitle>
          <DialogDescription>多选即可创建本机群聊。</DialogDescription>
        </DialogHeader>
        <Layout>
          {multi && (
            <Input
              aria-label="群聊名称"
              value={groupName}
              maxLength={32}
              onChange={(e) => setGroupName(e.target.value)}
              placeholder="群聊名称（选填）"
            />
          )}
        </Layout>
        <Layout className="-my-2 min-h-0 overflow-y-auto">
          {[...contacts, ...assistants].map((room) => (
            <Label
              key={room.id}
              className="min-h-13 cursor-pointer gap-3 rounded-xl px-2 hover:bg-muted"
            >
              <RoomAvatar room={room} className="size-9" />
              {room.name}
              {findAgent(room) && <AgentMark />}
              <Checkbox
                className="ml-auto"
                checked={selected.some((r) => r.id === room.id)}
                onCheckedChange={(checked) =>
                  setSelected(
                    checked
                      ? [...selected, room]
                      : selected.filter((r) => r.id !== room.id),
                  )
                }
              />
            </Label>
          ))}
        </Layout>
        <DialogFooter>
          <Button
            disabled={!selected.length}
            onClick={start}
            className="rounded-full"
          >
            {multi ? '创建群聊' : '开始聊天'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function availableRooms(groups: Room[]) {
  return [...groups, photoGroup, ...contacts, ...assistants];
}

export function RoomDirectory({
  history,
  groups,
  openRoom,
  createRoom,
  sharing,
}: {
  history: History;
  groups: Room[];
  openRoom: (room: Room) => void;
  createRoom: (room: Room) => boolean;
  sharing: boolean;
}) {
  const [query, setQuery] = useState('');
  const rooms = availableRooms(groups);
  function last(id: string) {
    return history[id]?.at(-1);
  }
  const items = rooms
    .filter((room) =>
      (room.name + ' @' + room.id)
        .toLowerCase()
        .includes(query.trim().toLowerCase()),
    )
    .sort((a, b) => (last(b.id)?.at ?? 0) - (last(a.id)?.at ?? 0));
  return (
    <Layout>
      <Layout flow="row" className="items-center gap-2 px-4 py-4 sm:px-6">
        <InputGroup className="rounded-2xl">
          <InputGroupInput
            aria-label="搜索会话"
            type="search"
            placeholder="搜索会话"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
          <InputGroupAddon>
            <Search aria-hidden />
          </InputGroupAddon>
        </InputGroup>
        <CreateChat openRoom={openRoom} createRoom={createRoom} />
      </Layout>
      <Heading level={2} className="px-5 py-1 text-sm font-semibold sm:px-6">
        {sharing ? '选择会话' : '会话'}
      </Heading>
      <ItemGroup className="gap-0 divide-y divide-border/60">
        {items.map((room) => {
          const recent = last(room.id);
          const agent = findAgent(room);
          return (
            <Item
              key={room.id}
              role="listitem"
              className="rounded-none border-0 p-0"
            >
              <Button
                variant="ghost"
                className="h-auto w-full min-w-0 justify-start gap-3 rounded-none px-4 py-3 text-left sm:px-6 md:h-auto"
                onClick={() => openRoom(room)}
              >
                <RoomAvatar room={room} />
                <Text className="flex min-w-0 flex-1 flex-col gap-1">
                  <Text className="flex items-center gap-1.5 text-[15px] font-semibold">
                    <Text className="truncate">{room.name}</Text>
                    {agent && <AgentMark />}
                  </Text>
                  <Text className="truncate text-sm font-normal text-muted-foreground">
                    {recent
                      ? recent.text || '分享了资料'
                      : (agent?.bio ??
                        (room.members
                          ? '群聊 · ' + (room.members.length + 1) + ' 人'
                          : '@' + room.id))}
                  </Text>
                </Text>
                {recent && (
                  <Text
                    as="time"
                    className="self-start text-xs font-normal text-muted-foreground"
                  >
                    {new Date(recent.at).toLocaleDateString('zh-CN', {
                      month: 'short',
                      day: 'numeric',
                    })}
                  </Text>
                )}
              </Button>
            </Item>
          );
        })}
      </ItemGroup>
      {!items.length && (
        <Text
          role="status"
          as="p"
          className="py-12 text-center text-sm text-muted-foreground"
        >
          没有找到会话
        </Text>
      )}
    </Layout>
  );
}
