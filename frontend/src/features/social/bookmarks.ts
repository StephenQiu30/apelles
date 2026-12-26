'use client';

import {useEffect, useMemo, useRef, useState} from 'react';
import {useSearchParams} from 'next/navigation';
import {toast} from 'sonner';
import {isAxiosError} from 'axios';
import {
  communityListMyFavorites,
  communityGetPost,
  communitySetFavorite,
} from '@/services/generated/api/community';
import type {SessionUser} from '@/lib/auth/roles';
import {isCommunityId, readEntry} from './community_content';
import {
  asMaterial,
  INITIAL_POSTS,
  OFFICIAL_PEOPLE,
  PEOPLE,
  type Post,
  type Person,
} from './feed/model';
import type {Material} from './context';
import {useLocalState} from './local_state';

type Marker = Pick<Material, 'id' | 'updatedAt'>;
type Index = {
  ids: string[];
  partial: boolean;
  items: Material[];
  failed?: boolean;
  key: string;
};
const empty: Marker[] = [];

async function resolveBookmarks(
  userId: string,
  key: string,
  includeBody: boolean,
  signal: AbortSignal,
): Promise<Index> {
  const response = await communityListMyFavorites({signal});
  const ids = Array.from(new Set((response ?? []).filter(isCommunityId)));
  const result: Index = {
    ids: ids.map((id) => 'post-' + id),
    partial: false,
    items: [],
    key,
  };
  if (!includeBody) return result;
  // The list is just pointers. Only a fresh, accessible post may provide content.
  const pending = ids.slice();
  const people = new Map<string, Person>();
  await Promise.all(
    Array.from({length: Math.min(4, pending.length)}, async () => {
      while (!signal.aborted && pending.length) {
        const id = pending.shift()!;
        try {
          const detail = await communityGetPost({id}, {signal});
          if (
            detail.id !== id ||
            detail.accessState !== 'full' ||
            detail.scope !== 'global' ||
            (detail.status && detail.status !== 'published')
          )
            continue;
          const post = readEntry(detail, userId, people);
          const updatedAt = Date.parse(
            detail.updatedAt ?? detail.createdAt ?? '',
          );
          result.items.push({
            ...asMaterial(post, people.get(post.author)!),
            updatedAt: Number.isFinite(updatedAt) ? updatedAt : detail.version,
          });
        } catch (error) {
          if (
            !isAxiosError(error) ||
            ![403, 404, 410].includes(error.response?.status ?? 0)
          )
            result.partial = true;
        }
      }
    }),
  );
  return result;
}

export function useBookmarks(user: SessionUser | null) {
  const view = useSearchParams().get('view');
  const includeBody =
    view === 'knowledge' || view === 'messages' || view === 'agents';
  const userId = user?.id;
  const [markers, setMarkers] = useLocalState<Marker[]>('bookmarks', empty);
  const [posts] = useLocalState<Post[]>('posts', INITIAL_POSTS);
  const [profile] = useLocalState('profile', {name: '小满'});
  const [index, setIndex] = useState<Index>();
  const [reload, refresh] = useState(0);
  const key = JSON.stringify([userId, includeBody, reload]);
  const pending = useRef(new Set<string>());
  const retryBookmarks = () => refresh((n) => n + 1);
  useEffect(() => {
    if (!userId) return;
    const controller = new AbortController();
    resolveBookmarks(userId, key, includeBody, controller.signal)
      .then((value) => {
        if (!controller.signal.aborted) setIndex(value);
      })
      .catch(() => {
        if (!controller.signal.aborted)
          setIndex({key, ids: [], items: [], partial: false, failed: true});
      });
    const refreshVisible = () => {
      if (document.visibilityState === 'visible') refresh((v) => v + 1);
    };
    document.addEventListener('visibilitychange', refreshVisible);
    return () => {
      controller.abort();
      document.removeEventListener('visibilitychange', refreshVisible);
    };
  }, [userId, key, includeBody]);
  const local = useMemo(() => {
    if (userId) return [];
    const byId = new Map(posts.map((post) => ['post-' + post.id, post]));
    return markers.flatMap((item) => {
      const post = byId.get(item?.id);
      if (!post) return [];
      const person = [...PEOPLE, ...OFFICIAL_PEOPLE].find(
        (p) => p.handle === post.author,
      ) ?? {
        handle: 'me',
        name: profile.name,
        bio: '',
        avatar: '',
      };
      return [{...asMaterial(post, person), updatedAt: item.updatedAt}];
    });
  }, [markers, posts, profile, userId]);
  const current = index?.key === key ? index : undefined;
  const bookmarks = userId ? (current?.items ?? []) : local;
  const bookmarkIds = new Set(
    userId ? current?.ids : local.map((item) => item.id),
  );
  const bookmarksLoading = Boolean(userId && !current);
  async function setBookmark(item: Material, save: boolean) {
    if (!userId) {
      return setMarkers((items) => {
        const rest = items.filter((entry) => entry?.id !== item.id);
        return save ? [{id: item.id, updatedAt: Date.now()}, ...rest] : rest;
      });
    }
    const postId = item.id.slice('post-'.length);
    if (!isCommunityId(postId) || pending.current.has(postId)) return false;
    pending.current.add(postId);
    try {
      const response = await communitySetFavorite({postId, saved: save});
      if (response.saved !== save) throw Error();
      setIndex((prev) => {
        if (!prev) return prev;
        const ids = prev.ids.filter((id) => id !== item.id);
        return {
          ...prev,
          ids: save ? [item.id, ...ids] : ids,
          items: prev.items.filter((m) => m.id !== item.id),
        };
      });
      if ((includeBody && save) || index?.failed) retryBookmarks();
      return true;
    } catch {
      toast.error('收藏更新失败，请检查权限后重试');
      return false;
    } finally {
      pending.current.delete(postId);
    }
  }
  function discardBookmarks(removed: Set<string>) {
    if (userId) {
      setIndex(
        (prev) =>
          prev && {
            ...prev,
            ids: prev.ids.filter((key) => !removed.has(key.slice(5))),
            items: prev.items.filter((m) => !removed.has(m.id.slice(5))),
          },
      );
    } else if (markers.some((m) => removed.has(m.id.slice(5)))) {
      setMarkers((items) => items.filter((m) => !removed.has(m.id.slice(5))));
    }
  }
  return {
    bookmarks,
    bookmarkIds,
    setBookmark,
    discardBookmarks,
    bookmarksLoading,
    bookmarksFailed: current?.failed || current?.partial,
    retryBookmarks,
  };
}
