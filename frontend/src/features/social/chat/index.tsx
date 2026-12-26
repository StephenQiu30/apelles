'use client';

import {useEffect, useState} from 'react';
import {useSearchParams} from 'next/navigation';
import {Layout} from '@/components/layout/layout';
import {
  useLocalState,
  useSocial,
  type Material,
} from '@/features/social/context';
import {Conversation} from './conversation';
import {AgentDirectory} from './directory';
import {MaterialLink} from './materials';
import {availableRooms, RoomDirectory, type History} from './rooms';
import {findAgent, type Room} from '../identity';

interface ChatProps {
  view: 'agents' | 'messages';
}

export function SocialChat({view}: ChatProps) {
  return <ChatScreen key={view} view={view} />;
}

function ChatScreen({view}: ChatProps) {
  const {handoff, clearHandoff, go} = useSocial();
  const roomId = useSearchParams().get('room');
  const [material, setMaterial] = useState(
    handoff?.kind === 'share' ? handoff.material : undefined,
  );
  // Only the room identifier is navigable. Never place text or source data in a URL.
  const [prefill, setPrefill] = useState<
    {id: string; draft?: string; material?: Material} | undefined
  >(
    handoff?.kind === 'ask'
      ? {id: 'apelles', material: handoff.material}
      : undefined,
  );
  const [history, setHistory] = useLocalState<History>('chat-history', {});
  const [groups, setGroups] = useLocalState<Room[]>('chat-groups', []);
  useEffect(() => {
    if (handoff) clearHandoff();
  }, [handoff, clearHandoff]);
  const active = availableRooms(groups).find(
    (room) => room.id === roomId && (view === 'messages' || findAgent(room)),
  );
  function openRoom(room: Room, draft?: string) {
    const next = new URL(location.href);
    next.searchParams.set('room', room.id);
    setPrefill({id: room.id, material, draft});
    setMaterial(undefined);
    window.history.pushState({fromChat: true}, '', next);
    window.scrollTo(0, 0);
  }
  if (active) {
    const initial = prefill?.id === active.id ? prefill : undefined;
    return (
      <Conversation
        key={active.id}
        room={active}
        history={history[active.id] ?? []}
        initialDraft={initial?.draft}
        initialMaterial={initial?.material}
        onBack={() => {
          setPrefill(undefined);
          if (window.history.state?.fromChat) window.history.back();
          else go(view);
        }}
        onSend={(message) => {
          const saved = setHistory((items) => ({
            ...items,
            [active.id]: [...(items[active.id] ?? []), message],
          }));
          if (saved) setPrefill(undefined);
          return saved;
        }}
        onDecide={(id, result) =>
          setHistory((items) => ({
            ...items,
            [active.id]: (items[active.id] ?? []).map((message) =>
              message.id === id && message.choice && !message.choice.result
                ? {...message, choice: {...message.choice, result}}
                : message,
            ),
          }))
        }
        remove={(id) =>
          setHistory((items) => ({
            ...items,
            [active.id]:
              items[active.id]?.filter((item) => item.id !== id) ?? [],
          }))
        }
      />
    );
  }
  if (view === 'agents')
    return (
      <AgentDirectory
        onChat={(agent, prompt) => {
          openRoom({id: agent.handle, name: agent.name}, prompt);
        }}
      />
    );
  return (
    <Layout>
      {material && (
        <Layout className="px-4 pt-4 sm:px-6">
          <MaterialLink
            item={material}
            onRemove={() => setMaterial(undefined)}
          />
        </Layout>
      )}
      <RoomDirectory
        history={history}
        groups={groups}
        openRoom={openRoom}
        createRoom={(room) => setGroups((current) => [room, ...current])}
        sharing={!!material}
      />
    </Layout>
  );
}
