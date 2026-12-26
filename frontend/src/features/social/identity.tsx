import {Aperture, Feather, Globe, Orbit, Users} from 'lucide-react';
import {cn} from 'cn';
import {Text} from '@/components/layout/typography';
import {Avatar, AvatarFallback, AvatarImage} from '@/components/ui/avatar';

export const agents = [
  {
    handle: 'apelles',
    name: 'Apelles',
    bio: '日常提问、整理想法与比较资料',
    icon: Orbit,
    prompt: '帮我比较两份资料',
  },
  {
    handle: 'iris',
    name: 'Iris',
    bio: '摄影构图、用光与后期建议',
    icon: Aperture,
    prompt: '路灯为什么会拍出星芒？',
  },
  {
    handle: 'atlas',
    name: 'Atlas',
    bio: '对照不同来源，梳理观点与证据',
    icon: Globe,
    prompt: '对照两份资料有哪些差异',
  },
  {
    handle: 'muse',
    name: 'Muse',
    bio: '打磨文字、标题与故事',
    icon: Feather,
    prompt: '将这段文字改成适合发帖的口吻',
  },
];

export type Agent = (typeof agents)[number];

export const people = [
  {handle: 'linyi', name: '林一', avatar: '/social/avatar-1.webp'},
  {handle: 'xiangnan', name: '向南', avatar: '/social/avatar-2.webp'},
  {handle: 'luye', name: '陆野', avatar: '/social/avatar-3.webp'},
  {handle: 'summer', name: '夏天', avatar: '/social/avatar-4.webp'},
];

export interface Room {
  id: string;
  name: string;
  members?: string[];
}

export function findAgent(room: Room) {
  return agents.find((item) => item.handle === room.id);
}

export function AgentAvatar({
  handle,
  className,
}: {
  handle: string;
  className?: string;
}) {
  const Icon = agents.find((agent) => agent.handle === handle)?.icon ?? Orbit;
  return (
    <Avatar aria-hidden className={cn('size-11 rounded-full', className)}>
      <AvatarFallback
        className={cn(
          'rounded-full text-foreground',
          handle === 'apelles' && 'bg-primary text-primary-foreground',
        )}
      >
        <Icon strokeWidth={1.65} className="size-[55%]" />
      </AvatarFallback>
    </Avatar>
  );
}

export function RoomAvatar({
  room,
  className,
}: {
  room: Room;
  className?: string;
}) {
  if (findAgent(room))
    return <AgentAvatar handle={room.id} className={className} />;
  const person = people.find((p) => p.handle === room.id);
  return (
    <Avatar
      aria-hidden
      className={cn('size-11 overflow-hidden rounded-full', className)}
    >
      {person && (
        <AvatarImage src={person.avatar} alt="" className="rounded-full" />
      )}
      <AvatarFallback className="rounded-full text-foreground">
        {room.members ? (
          <Users className="size-1/2" strokeWidth={1.65} />
        ) : (
          room.name.slice(0, 1)
        )}
      </AvatarFallback>
    </Avatar>
  );
}

export function AgentMark() {
  return (
    <Text className="inline-flex shrink-0 items-center rounded bg-muted px-1 text-[10px] leading-4 font-semibold text-muted-foreground">
      AI<Text className="sr-only"> 官方助手</Text>
    </Text>
  );
}
