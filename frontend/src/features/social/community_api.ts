'use client';

import {useEffect, useState} from 'react';
import {useSearchParams} from 'next/navigation';
import {toast} from 'sonner';
import {isAxiosError} from 'axios';
import {
  communityListPosts,
  communityGetPost,
  communityGetReaction,
  communityCreatePost,
  communityCreateComment,
  communitySetReaction,
  communityDeleteComment,
  communityDeletePost,
} from '@/services/generated/api/community';
import {useSocial} from './context';
import {
  commentKey,
  readEntry,
  isCommunityId,
  richTextBody,
  publicPost,
} from './community_content';
import type {Person, Post} from './feed/model';

const pageSize = 16;
interface Snapshot {
  posts: Post[];
  people: Person[];
  liked: string[];
  page: number;
  hasMore: boolean;
}
const empty: Snapshot = {
  posts: [],
  people: [],
  liked: [],
  page: 0,
  hasMore: false,
};
async function loadPage(
  userId: string,
  page: number,
  selected: string,
  signal?: AbortSignal,
): Promise<Snapshot> {
  const id = selected.split('~')[0];
  if (id && !isCommunityId(id)) throw Error('无效帖子');
  const people = new Map<string, Person>();
  const posts: Post[] = [];
  let hasMore = false;
  if (id) {
    const detail = await communityGetPost({id}, {signal});
    if (
      detail.id !== id ||
      detail.scope !== 'global' ||
      detail.accessState !== 'full'
    )
      return empty;
    posts.push(readEntry(detail, userId, people));
    for (const comment of detail.comments ?? []) {
      if (comment.id && isCommunityId(comment.id))
        posts.push(readEntry({...comment, postId: id}, userId, people));
    }
  } else {
    const result = await communityListPosts(
      {scope: 'global', page, pageSize},
      {signal},
    );
    for (const item of result.items ?? []) {
      if (item.id && isCommunityId(item.id) && item.scope === 'global')
        posts.push(readEntry(item, userId, people));
    }
    hasMore = page * pageSize < (result.total ?? 0);
  }
  const liked: string[] = [];
  // Limit parallel reads until the list endpoint supplies reaction summaries.
  const queue = posts.slice();
  await Promise.all(
    Array.from({length: 4}, async () => {
      while (queue.length && !signal?.aborted) {
        const post = queue.shift()!;
        const reaction = await communityGetReaction(
          {
            targetId: post.id.split('~').at(-1)!,
            targetType: post.parent ? 'comment' : 'post',
          },
          {signal},
        ).catch(() => null);
        if (reaction?.myReaction === 'like') liked.push(post.id);
        post.likes = reaction?.likes;
      }
    }),
  );
  return {
    posts,
    people: [...people.values()],
    liked,
    page,
    hasMore,
  };
}
function append(current: Snapshot, next: Snapshot): Snapshot {
  return {
    ...next,
    posts: [
      ...current.posts,
      ...next.posts.filter(
        (post) => !current.posts.some((p) => p.id === post.id),
      ),
    ],
    people: [
      ...new Map(
        [...current.people, ...next.people].map((p) => [p.handle, p]),
      ).values(),
    ],
    liked: [...new Set([...current.liked, ...next.liked])],
  };
}
interface LoadResult {
  key: string;
  data: Snapshot;
  error: string | null;
}

export function useCommunityApi() {
  const {user} = useSocial();
  const userId = user?.id;
  const params = useSearchParams();
  const selected =
    params
      .get('post')
      ?.replace(/^post-/, '')
      .split('~')[0] ?? '';
  const notices =
    params.get('view') === 'activity' && !selected && !params.has('person');
  const [attempt, setAttempt] = useState(0);
  // Keep the paginated feed mounted while a thread is open so Back restores its position.
  const [list, setList] = useState<LoadResult>();
  const [thread, setThread] = useState<LoadResult>();
  const result = selected ? thread : list;
  const [loadingMore, setLoadingMore] = useState(false);
  const key = JSON.stringify([userId, selected, attempt]);
  const cached = !selected && list?.key === key;
  useEffect(() => {
    if (!userId || notices || cached) return;
    const controller = new AbortController();
    const store = selected ? setThread : setList;
    loadPage(userId, 1, selected, controller.signal)
      .then((data) => {
        if (!controller.signal.aborted) store({key, data, error: null});
      })
      .catch((err) => {
        if (controller.signal.aborted) return;
        const unavailable =
          selected &&
          isAxiosError(err) &&
          [403, 404, 410].includes(err.response?.status ?? 0);
        store({
          key,
          data: empty,
          error: unavailable ? null : '社区暂时不可用，请稍后重试',
        });
      });
    return () => controller.abort();
  }, [key, userId, selected, cached, notices]);
  const data = result?.key === key ? result.data : empty;
  function change(update: (prev: Snapshot) => Snapshot) {
    for (const store of [setList, setThread]) {
      store((prev) => (prev ? {...prev, data: update(prev.data)} : prev));
    }
  }
  async function loadMore() {
    if (!userId || !data.hasMore || loadingMore) return;
    setLoadingMore(true);
    try {
      const page = await loadPage(userId, data.page + 1, '');
      setList((prev) =>
        prev?.key === key ? {...prev, data: append(prev.data, page)} : prev,
      );
    } catch {
      toast.error('加载失败，请重试');
    } finally {
      setLoadingMore(false);
    }
  }
  async function publish(draft: Post) {
    if (!userId) throw Error('请先登录');
    const text = draft.text.trim();
    let id: string;
    let replyTo = draft.parent;
    if (draft.parent) {
      const [root, commentId] = draft.parent.split('~');
      const parent = data.posts.find((p) => p.id === draft.parent);
      const parentCommentId = parent?.parent?.split('~')[1] || commentId;
      const created = await communityCreateComment(
        {id: root},
        {body: richTextBody(text), parentCommentId, requestId: draft.id},
      );
      if (!created.id) throw Error('未返回评论');
      id = commentKey(root, created.id);
      replyTo = parentCommentId ? commentKey(root, parentCommentId) : root;
    } else {
      const created = await communityCreatePost(publicPost(draft));
      if (!created.id) throw Error('未返回帖子');
      id = created.id;
    }
    const entry = {
      ...draft,
      id,
      parent: replyTo,
      text: draft.publicSummary ?? text,
    };
    change((prev) => ({
      ...prev,
      posts: [entry, ...prev.posts.filter((p) => p.id !== id)],
    }));
    return entry;
  }
  async function toggleLike(post: Post) {
    const value = data.liked.includes(post.id) ? 'none' : 'like';
    const summary = await communitySetReaction({
      targetType: post.parent ? 'comment' : 'post',
      targetId: post.id.split('~').at(-1)!,
      value,
    });
    change((prev) => ({
      ...prev,
      liked: [
        ...prev.liked.filter((id) => id !== post.id),
        ...((summary.myReaction ?? value) === 'like' ? [post.id] : []),
      ],
      posts: prev.posts.map((p) =>
        p.id === post.id ? {...p, likes: summary.likes} : p,
      ),
    }));
  }
  async function remove(post: Post) {
    if (post.parent) await communityDeleteComment({id: post.id.split('~')[1]});
    else await communityDeletePost({id: post.id});
    change((prev) => ({
      ...prev,
      posts: prev.posts.filter(
        (p) =>
          p.id !== post.id &&
          p.parent !== post.id &&
          !p.id.startsWith(post.id + '~'),
      ),
    }));
  }
  return {
    ...data,
    live: Boolean(userId),
    loading: Boolean(userId) && result?.key !== key,
    error: result?.error ?? null,
    retry: () => setAttempt((n) => n + 1),
    publish,
    toggleLike,
    remove,
    loadMore,
    loadingMore,
  };
}
