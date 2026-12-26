import {useState} from 'react';
import {useSearchParams} from 'next/navigation';
import {toast} from 'sonner';
import {useSocial, useLocalState} from '@/features/social/context';
import {useCommunityApi} from '@/features/social/community_api';
import {
  asMaterial,
  INITIAL_POSTS,
  PEOPLE,
  OFFICIAL_PEOPLE,
  toggleItem,
  type Person,
  type Post,
  type Photo,
  type ComposerTarget,
} from './model';

function visit(key: 'post' | 'person', value: string) {
  const url = new URL(location.href);
  url.searchParams.delete('person');
  url.searchParams.delete('post');
  url.searchParams.set(key, key === 'post' ? 'post-' + value : value);
  window.history.pushState({fromFeed: true}, '', url);
  window.scrollTo(0, 0);
}

export function useFeed() {
  const {user, go, discardBookmarks, setComposeOpen} = useSocial();
  const search = useSearchParams();
  const source = useCommunityApi();
  const {live} = source;
  const [entries, setEntries] = useLocalState<Post[]>('posts', INITIAL_POSTS);
  const [likes, setLikes] = useLocalState<string[]>('likes', []);
  const [reposts, setReposts] = useLocalState<string[]>('reposts', []);
  const [peopleFollowed, setFollowed] = useLocalState<string[]>('followed', []);
  const [agentFollows, setAgentFollows] = useLocalState<string[]>(
    'followed-agents',
    [],
  );
  const followed = [...peopleFollowed, ...agentFollows];
  const [hidden, setHidden] = useLocalState<string[]>('hidden', []);
  const [profile, setProfile] = useLocalState('profile', {
    name: '小满',
    bio: '记录日常，也记录偶尔冒出来的想法。',
  });
  const [target, setTarget] = useState<ComposerTarget>();
  const [query, setQuery] = useState('');
  const [deleting, setDeleting] = useState<Post>();
  const [reporting, setReporting] = useState<Post>();
  const [preview, setPreview] = useState<Photo>();
  const [pending, setPending] = useState<string[]>([]);
  const self: Person = {
    name: user?.nickname || profile.name,
    handle: 'me',
    bio: user ? '' : profile.bio,
    avatar: user ? '' : '/social/avatar-5.webp',
  };
  const posts = (live ? source.posts : entries).filter(
    (post) => !hidden.includes(post.id),
  );
  const people = live
    ? source.people.filter((person) => person.handle !== 'me')
    : PEOPLE;
  const postById = new Map(posts.map((post) => [post.id, post]));
  const personById = new Map(
    [...people, ...OFFICIAL_PEOPLE, self].map((person) => [
      person.handle,
      person,
    ]),
  );
  function person(handle: string): Person {
    return (
      personById.get(handle) ?? {name: '社区用户', handle, avatar: '', bio: ''}
    );
  }
  function back() {
    if (window.history.state?.fromFeed) {
      window.history.back();
      return;
    }
    const url = new URL(location.href);
    url.searchParams.delete('post');
    url.searchParams.delete('person');
    window.history.replaceState(null, '', url);
    window.scrollTo(0, 0);
  }
  function openPost(id: string) {
    visit('post', id);
  }
  function openPerson(id: string) {
    if (id === 'me') go('profile');
    else if (personById.get(id)?.official) {
      window.history.pushState(
        null,
        '',
        '/?view=agents&agent=' + encodeURIComponent(id),
      );
      window.scrollTo(0, 0);
    } else visit('person', id);
  }
  function follow(id: string) {
    const change = personById.get(id)?.official ? setAgentFollows : setFollowed;
    if (!change((current) => toggleItem(current, id))) return;
    if (live) toast('关注列表仅保存在本机');
  }
  function repost(id: string) {
    if (!setReposts((current) => toggleItem(current, id))) return;
    toast(reposts.includes(id) ? '已取消转发' : '已转发到个人主页');
  }
  function hide(id: string) {
    if (!setHidden((current) => [...current, id])) return;
    toast('已隐藏这条帖子', {
      action: {
        label: '撤销',
        onClick: () =>
          setHidden((current) => current.filter((value) => value !== id)),
      },
    });
  }
  async function like(post: Post) {
    if (!live) {
      setLikes((current) => toggleItem(current, post.id));
      return;
    }
    if (pending.includes(post.id)) return;
    setPending((ids) => [...ids, post.id]);
    try {
      await source.toggleLike(post);
    } catch {
      toast.error('点赞失败，请检查权限后重试');
    } finally {
      setPending((ids) => ids.filter((id) => id !== post.id));
    }
  }
  function compose(next?: ComposerTarget) {
    setTarget(next);
    setComposeOpen(true);
  }
  async function publish(post: Post) {
    if (target && !postById.has(target.post.id)) throw Error('原帖不可用');
    const entry = live ? await source.publish(post) : post;
    if (!live && !setEntries((items) => [post, ...items]))
      throw Error('本机保存失败');
    if (entry.parent) {
      if (search.get('post') !== 'post-' + entry.parent) openPost(entry.parent);
    } else if (search.has('view') || search.has('post') || search.has('person'))
      openPost(entry.id);
    else window.scrollTo(0, 0);
  }
  async function remove(post: Post) {
    const removed = new Set([post.id]);
    if (live) {
      try {
        await source.remove(post);
      } catch {
        toast.error('删除失败，请检查权限后重试');
        return;
      }
    } else {
      for (const item of entries.slice().reverse()) {
        if (item.parent && removed.has(item.parent)) removed.add(item.id);
      }
      if (
        !setEntries((current) =>
          current.filter((entry) => !removed.has(entry.id)),
        )
      )
        return;
      setReposts((current) => current.filter((id) => !removed.has(id)));
      setLikes((current) => current.filter((id) => !removed.has(id)));
    }
    discardBookmarks(removed);
    if (removed.has(search.get('post')?.slice(5) ?? '')) back();
    toast('已删除');
  }
  function material(post: Post) {
    return asMaterial(post, person(post.author));
  }
  return {
    live,
    error: source.error,
    retry: source.retry,
    loading: source.loading,
    hasMore: source.hasMore,
    loadMore: source.loadMore,
    loadingMore: source.loadingMore,
    posts,
    people,
    query,
    setQuery,
    person,
    personById,
    postById,
    self,
    setProfile,
    activePost: search.get('post')?.replace(/^post-/, ''),
    activePerson: search.get('person'),
    openPost,
    openPerson,
    back,
    likes: live ? source.liked : likes,
    like,
    pending,
    followed,
    follow,
    reposts,
    repost,
    hide,
    hidden,
    setHidden,
    material,
    deleting,
    setDeleting,
    reporting,
    setReporting,
    remove,
    preview,
    setPreview,
    target,
    setTarget,
    compose,
    publish,
  };
}
export type Feed = ReturnType<typeof useFeed>;
