import {cn} from 'cn';
import {Avatar, AvatarFallback, AvatarImage} from '@/components/ui/avatar';
import {Button} from '@/components/ui/button';
import {AgentAvatar} from '../identity';
import type {Person} from './model';

export function Portrait({
  person,
  large = false,
}: {
  person: Person;
  large?: boolean;
}) {
  if (person.official)
    return (
      <AgentAvatar
        handle={person.handle}
        className={large ? 'size-19' : 'size-10'}
      />
    );
  return (
    <Avatar
      className={cn(
        'rounded-full overflow-hidden',
        large ? 'size-19' : 'size-10',
      )}
    >
      {person.avatar && (
        <AvatarImage src={person.avatar} className="rounded-full" alt="" />
      )}
      <AvatarFallback className="rounded-full">
        {person.name.slice(0, 1)}
      </AvatarFallback>
    </Avatar>
  );
}

export function FollowButton({
  active,
  onClick,
}: {
  active: boolean;
  onClick: () => void;
}) {
  return (
    <Button
      variant={active ? 'outline' : 'default'}
      size="sm"
      aria-pressed={active}
      className="h-11 min-w-20 rounded-full font-medium md:h-9"
      onClick={onClick}
    >
      {active ? '已关注' : '关注'}
    </Button>
  );
}
