import {agents, people} from '@/features/social/identity';
import type {Material} from '@/features/social/context';

export interface Person {
  handle: string;
  name: string;
  bio: string;
  avatar: string;
  official?: boolean;
}

export interface Photo {
  src: string;
  alt: string;
}

export interface Post {
  id: string;
  author: string;
  text: string;
  publicSummary?: string;
  time: string;
  photo?: Photo;
  parent?: string;
  quote?: string;
  likes?: number;
  reposts?: number;
}

export type ComposerTarget = {kind: 'reply' | 'quote'; post: Post};

const bios: Record<string, string> = {
  linyi: '在海边住，偶尔拍照。',
  xiangnan: '交换耳机里的歌，也交换读完的书。',
  luye: '建筑、散步和手冲咖啡。',
  summer: '花店里有一只叫八月的猫。',
};
export const PEOPLE: Person[] = people.map((person) => ({
  ...person,
  bio: bios[person.handle],
}));

export const OFFICIAL_PEOPLE: Person[] = agents.map(({handle, name, bio}) => ({
  handle,
  name,
  bio,
  avatar: '',
  official: true,
}));

export const INITIAL_POSTS: Post[] = [
  {
    id: 'coast',
    author: 'linyi',
    time: '8 分钟',
    text: '原本只想去海边走十分钟，结果一直站到天黑。',
    photo: {src: '/social/coast.webp', alt: '夕阳下，骑车人经过镰仓海岸'},
    likes: 128,
    reposts: 6,
  },
  {
    id: 'reading',
    author: 'xiangnan',
    time: '26 分钟',
    text: '你们最近读到过什么舍不得翻篇的书吗？\n想给下个月的通勤找个伴。',
    likes: 42,
    reposts: 3,
  },
  {
    id: 'cafe',
    author: 'luye',
    time: '1 小时',
    text: '周末换了一条路走，发现一家不用排队的小店。窗边刚好有个空位。',
    photo: {src: '/social/cafe.webp', alt: '散步时路过的咖啡店'},
    likes: 86,
    reposts: 5,
  },
  {
    id: 'cat',
    author: 'summer',
    time: '2 小时',
    text: '开门的时候发现，猫已经在门口坐好了。它比我更像这家花店的老板。',
    likes: 67,
    reposts: 2,
  },
  {
    id: 'walk',
    author: 'me',
    time: '昨天',
    text: '最近开始记录每天散步时听见的声音。今天是风吹过竹林，还有远处的自行车铃。',
    likes: 12,
    reposts: 1,
  },
  {
    id: 'sea-sound',
    author: 'summer',
    parent: 'coast',
    time: '6 分钟',
    text: '看着照片，感觉耳边都有海浪声了。',
    likes: 9,
  },
  {
    id: 'sea-time',
    author: 'luye',
    parent: 'coast',
    time: '5 分钟',
    text: '几点拍的？上次去正好赶上阴天。',
    likes: 3,
  },
  {
    id: 'sea-answer',
    author: 'linyi',
    parent: 'sea-time',
    time: '2 分钟',
    text: '日落前半小时就到了，最喜欢太阳刚落下去那一会儿。',
    likes: 5,
  },
  {
    id: 'sea-light',
    author: 'xiangnan',
    parent: 'coast',
    time: '1 分钟',
    text: '@iris 拍逆光时，怎么保留天空的渐变色？',
  },
  {
    id: 'iris-sky',
    author: 'iris',
    parent: 'sea-light',
    time: '示例',
    text: '先点一下太阳旁边的天空测光，再把曝光稍微往下拉。等云边的亮色分出来，前景留成剪影也很好看。',
  },
  {
    id: 'book',
    author: 'linyi',
    parent: 'reading',
    time: '21 分钟',
    text: '《冬牧场》。一章刚好一趟地铁。',
    likes: 16,
  },
  {
    id: 'book-2',
    author: 'summer',
    parent: 'reading',
    time: '17 分钟',
    text: '最近重读《城南旧事》，还挺适合在路上看的。',
    likes: 8,
  },
  {
    id: 'table',
    author: 'xiangnan',
    parent: 'cafe',
    time: '32 分钟',
    text: '我可以在这里看一下午书。',
    likes: 4,
  },
  {
    id: 'bird',
    author: 'linyi',
    parent: 'walk',
    time: '昨天',
    text: '下次试试天刚亮的时候，鸟鸣特别热闹。',
    likes: 1,
  },
];

export const ACTIVITY = [
  {id: 'bird', author: 'linyi', label: '回复了你', post: 'bird', time: '昨天'},
  {id: 'follow', author: 'summer', label: '关注了你', time: '昨天'},
  {
    id: 'like',
    author: 'xiangnan',
    label: '喜欢了你的帖子',
    post: 'walk',
    time: '昨天',
  },
];

export function toggleItem(items: string[], id: string): string[] {
  return items.includes(id)
    ? items.filter((item) => item !== id)
    : [id, ...items];
}

export function asMaterial(post: Post, author: Person): Material {
  const text = post.text || post.photo?.alt || '图片';
  return {
    id: 'post-' + post.id,
    url: '/?post=post-' + encodeURIComponent(post.id),
    title: text.split('\n')[0].slice(0, 42),
    text,
    author: author.name,
  };
}
