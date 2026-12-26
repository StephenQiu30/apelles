'use client';

import {
  createContext,
  useContext,
  useCallback,
  useState,
  type Dispatch,
  type ReactNode,
  type SetStateAction,
} from 'react';
import {AccountContext, useLocalState, type LocalSetter} from './local_state';
import {useBookmarks} from './bookmarks';
import type {SessionUser} from '@/lib/auth/roles';
import {destination, type SocialView} from './navigation';

export {useLocalState} from './local_state';

export interface Material {
  id: string;
  title: string;
  text: string;
  author?: string;
  url?: string;
  collection?: string;
  updatedAt?: number;
  kind?: 'note' | 'file';
  sourceId?: string;
  excerpt?: {start: number; end: number; version?: number};
}

type Handoff = {kind: 'ask' | 'share'; material: Material};
interface SocialState extends ReturnType<typeof useBookmarks> {
  user: SessionUser | null;
  go: (view: SocialView) => void;
  ask: (material: Material) => void;
  share: (material: Material) => void;
  handoff: Handoff | null;
  clearHandoff: () => void;
  materials: Material[];
  setMaterials: LocalSetter<Material[]>;
  composeOpen: boolean;
  setComposeOpen: Dispatch<SetStateAction<boolean>>;
}
const SocialContext = createContext<SocialState | null>(null);

export function useSocial() {
  const state = useContext(SocialContext);
  if (!state) throw new Error('缺少社交页面上下文');
  return state;
}

export function SocialProvider({
  user,
  children,
}: {
  user: SessionUser | null;
  children: ReactNode;
}) {
  const scope = user ? 'user:' + encodeURIComponent(user.id) : 'visitor';
  return (
    <AccountContext.Provider value={scope}>
      <Session key={scope} user={user}>
        {children}
      </Session>
    </AccountContext.Provider>
  );
}
function Session({
  user,
  children,
}: {
  user: SessionUser | null;
  children: ReactNode;
}) {
  const library = useBookmarks(user);
  const [materials, setMaterials] = useLocalState<Material[]>('materials', []);
  const [composeOpen, setComposeOpen] = useState(false);
  const [handoff, setHandoff] = useState<Handoff | null>(null);
  const navigate = useCallback((view: SocialView, room?: string) => {
    const path =
      destination(view) + (room ? '&room=' + encodeURIComponent(room) : '');
    if (location.pathname + location.search !== path)
      window.history.pushState(null, '', path);
    window.scrollTo(0, 0);
  }, []);
  const go = useCallback(
    (view: SocialView) => {
      setHandoff(null);
      setComposeOpen(false);
      navigate(view);
    },
    [navigate],
  );
  const ask = useCallback(
    (material: Material) => {
      setHandoff({kind: 'ask', material});
      navigate('agents', 'apelles');
    },
    [navigate],
  );
  const share = useCallback(
    (material: Material) => {
      setHandoff({kind: 'share', material});
      navigate('messages');
    },
    [navigate],
  );
  const clearHandoff = useCallback(() => setHandoff(null), []);
  return (
    <SocialContext.Provider
      value={{
        user,
        go,
        ask,
        share,
        handoff,
        clearHandoff,
        ...library,
        materials,
        setMaterials,
        composeOpen,
        setComposeOpen,
      }}
    >
      {children}
    </SocialContext.Provider>
  );
}
