import {Fragment, useEffect, useRef, useState} from 'react';
import dynamic from 'next/dynamic';
import Link from 'next/link';
import {
  ArrowLeft,
  ArrowUp,
  AtSign,
  BookmarkPlus,
  Copy,
  Ellipsis,
  Reply,
  Trash2,
  X,
} from 'lucide-react';
import {toast} from 'sonner';
import {Layout} from '@/components/layout/layout';
import {Heading, Text} from '@/components/layout/typography';
import {Bubble, BubbleContent} from '@/components/ui/bubble';
import {Button} from '@/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import {Message, MessageContent, MessageFooter} from '@/components/ui/message';
import {Textarea} from '@/components/ui/textarea';
import {useSocial, type Material} from '@/features/social/context';
import {excerptOf} from '@/features/social/knowledge/library';
import {
  AgentMark,
  RoomAvatar,
  findAgent,
  people,
  agents,
  type Room,
} from '../identity';
import {MaterialLink, MaterialPicker, reference} from './materials';
import type {LocalMessage} from './rooms';

import {comparisonPrompt, type Decision} from './comparison';

const ComparisonMessage = dynamic(
  () => import('./comparison_message').then((m) => m.ComparisonMessage),
  {
    loading: () => (
      <Text variant="meta" role="status">
        正在准备资料…
      </Text>
    ),
  },
);

interface ConversationProps {
  onDecide: (id: string, result: Decision) => void;
  room: Room;
  history: LocalMessage[];
  initialDraft?: string;
  initialMaterial?: Material;
  onBack: () => void;
  onSend: (message: LocalMessage) => boolean;
  remove: (id: string) => void;
}

function MessageActions({
  message,
  quote,
  remove,
}: {
  message: LocalMessage;
  quote: () => void;
  remove: () => void;
}) {
  const {setMaterials} = useSocial();
  function saveNote() {
    const note: Material = {
      id: 'material-' + crypto.randomUUID(),
      kind: 'note',
      title: message.text.split('\n')[0].slice(0, 50),
      text: message.text,
      updatedAt: Date.now(),
    };
    if (setMaterials((items) => [note, ...items]))
      toast.success('已保存为本机笔记');
  }
  async function copy() {
    try {
      await navigator.clipboard.writeText(message.text);
      toast.success('已复制文字');
    } catch {
      toast.error('无法复制，请手动选择文字');
    }
  }
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="ghost"
          size="icon-lg"
          className="rounded-full text-muted-foreground"
          aria-label="消息操作"
        >
          <Ellipsis aria-hidden />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem onSelect={quote}>
          <Reply aria-hidden />
          回复
        </DropdownMenuItem>
        {message.text && (
          <DropdownMenuItem onSelect={copy}>
            <Copy aria-hidden />
            复制文字
          </DropdownMenuItem>
        )}
        {message.text && (
          <DropdownMenuItem onSelect={saveNote}>
            <BookmarkPlus aria-hidden />
            存为笔记
          </DropdownMenuItem>
        )}
        <DropdownMenuItem onSelect={remove}>
          <Trash2 aria-hidden />
          移除本机消息
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

export function Conversation({
  room,
  initialDraft,
  initialMaterial,
  history,
  onSend,
  onDecide,
  remove,
  onBack,
}: ConversationProps) {
  const {materials, bookmarks} = useSocial();
  const agent = findAgent(room);
  const [text, setText] = useState(initialDraft ?? '');
  const [selected, setSelected] = useState<string[]>(() =>
    initialMaterial ? [reference(initialMaterial)] : [],
  );
  const [replyId, setReplyId] = useState<string>();
  const reply = history.find((entry) => entry.id === replyId);
  const input = useRef<HTMLTextAreaElement>(null);
  const scroll = useRef<HTMLDivElement>(null);
  const memberNames = room.members
    ?.map((id) => [...agents, ...people].find((p) => p.handle === id)?.name)
    .filter(Boolean)
    .join('、');
  const groupAgents = agents.filter((a) => room.members?.includes(a.handle));
  const groupAgent = groupAgents[0];
  const sources = [...materials, ...bookmarks];
  const [temporarySource] = useState(() =>
    initialMaterial && !sources.some((item) => item.id === initialMaterial.id)
      ? initialMaterial
      : undefined,
  );
  const available = new Map(sources.map((item) => [reference(item), item]));
  function resolveExcerpt(sourceId?: string, range?: Material['excerpt']) {
    if (!sourceId || !range) return;
    const source = sources.find((item) => item.id === sourceId);
    const excerpt = excerptOf(source, range);
    if (source && excerpt)
      return {
        id: sourceId,
        title: source.title + ' · 选段',
        text: excerpt,
        sourceId,
        excerpt: range,
      };
  }
  if (
    temporarySource &&
    (!temporarySource.excerpt ||
      resolveExcerpt(temporarySource.sourceId, temporarySource.excerpt))
  ) {
    available.set(reference(temporarySource), temporarySource);
  }
  const attachments = selected.flatMap((id) => available.get(id) ?? []);
  const hasMissingSource = selected.length !== attachments.length;
  const disabled = hasMissingSource || (!text.trim() && !attachments.length);
  const last = history.at(-1)?.id;
  useEffect(() => {
    if (scroll.current) scroll.current.scrollTop = scroll.current.scrollHeight;
  }, [last]);

  function send(at: number) {
    if (disabled) return;
    const id = crypto.randomUUID();
    const message: LocalMessage = {
      id,
      choice: agent && comparisonPrompt(agent.handle, text.trim(), id),
      text: text.trim(),
      at,
      replyTo: reply?.id,
      references: attachments.map((item) => ({
        key: reference(item),
        url: item.url?.startsWith('/?post=') ? item.url : undefined,
        sourceId: item === temporarySource ? item.sourceId : undefined,
        excerpt: item === temporarySource ? item.excerpt : undefined,
      })),
    };
    if (!onSend(message)) return;
    setText('');
    setSelected([]);
    setReplyId(undefined);
    input.current?.focus();
  }
  function quoteText(id: string) {
    const target = history.find((m) => m.id === id);
    return target ? target.text || '分享了资料' : '原消息已移除';
  }
  function mention(handle: string) {
    const tag = '@' + handle + ' ';
    if (!text.startsWith(tag)) setText(tag + text);
    input.current?.focus();
  }
  return (
    <Layout flow="stack" className="h-[var(--social-height)] min-h-72 min-w-0">
      <Layout
        as="header"
        flow="row"
        className="items-center gap-2 border-b border-border px-2 py-2 sm:px-4"
      >
        <Button
          variant="ghost"
          size="icon-lg"
          aria-label="返回列表"
          className="rounded-full"
          onClick={onBack}
        >
          <ArrowLeft aria-hidden className="size-5" />
        </Button>
        <RoomAvatar room={room} className="size-9" />
        <Layout className="min-w-0 flex-1">
          <Heading
            level={2}
            className="flex items-center gap-1.5 text-[15px] font-semibold"
          >
            <Text className="truncate">{room.name}</Text>
            {agent && <AgentMark />}
            {room.members && (
              <Text className="font-normal text-muted-foreground">
                ({room.members.length + 1})
              </Text>
            )}
          </Heading>
          <Text className="block truncate text-xs text-muted-foreground">
            {agent ? '本机演示 · 未连接模型' : '本机演示 · 不会发送给对方'}
          </Text>
        </Layout>
      </Layout>
      <Layout
        ref={scroll}
        role="log"
        aria-label="会话记录"
        flow="stack"
        className="min-h-0 flex-1 gap-4 overflow-y-auto overscroll-contain px-4 py-5 sm:px-6"
      >
        {!history.length && (
          <Layout
            flow="stack"
            className="my-auto items-center gap-3 text-center"
          >
            <RoomAvatar room={room} className="size-16" />
            <Heading
              level={3}
              className="max-w-full text-xl font-semibold wrap-anywhere"
            >
              {agent ? '问 ' + agent.name : room.name}
            </Heading>
            <Text className="text-sm text-muted-foreground">
              {agent?.bio ??
                (memberNames ? memberNames + ' 和你' : '@' + room.id)}
            </Text>
            {agent && !text && (
              <Button
                variant="outline"
                className="mt-1 h-auto min-h-11 max-w-full rounded-2xl py-2 text-sm font-normal whitespace-normal md:h-auto"
                onClick={() => {
                  setText(agent.prompt);
                  input.current?.focus();
                }}
              >
                {agent.prompt}
              </Button>
            )}
          </Layout>
        )}
        {history.map((message) => (
          <Fragment key={message.id}>
            <Message align="end">
              <MessageContent className="w-fit max-w-[80%] items-end gap-1">
                {message.replyTo && (
                  <Text className="max-w-full truncate text-xs text-muted-foreground">
                    回复 · {quoteText(message.replyTo)}
                  </Text>
                )}
                {message.references.map(({key, url, sourceId, excerpt}) => {
                  const source =
                    available.get(key) ?? resolveExcerpt(sourceId, excerpt);
                  if (source) return <MaterialLink key={key} item={source} />;
                  if (url?.startsWith('/?post='))
                    return (
                      <Link
                        key={key}
                        href={url}
                        className="text-sm underline underline-offset-4"
                      >
                        查看分享的帖子
                      </Link>
                    );
                  return (
                    <Text key={key} variant="meta">
                      资料已变更或不可用
                    </Text>
                  );
                })}
                {message.text && (
                  <Bubble className="max-w-full">
                    <BubbleContent className="rounded-2xl rounded-br-md text-[15px]/6 wrap-anywhere whitespace-pre-wrap">
                      {message.text}
                    </BubbleContent>
                  </Bubble>
                )}
                <MessageFooter className="px-0">
                  <Text as="time">
                    {new Date(message.at).toLocaleTimeString('zh-CN', {
                      hour: '2-digit',
                      minute: '2-digit',
                    })}
                  </Text>
                </MessageFooter>
              </MessageContent>
              <MessageActions
                message={message}
                quote={() => {
                  setReplyId(message.id);
                  input.current?.focus();
                }}
                remove={() => remove(message.id)}
              />
            </Message>
            {agent && message.choice && (
              <ComparisonMessage
                agent={agent}
                id={message.id}
                choice={message.choice}
                initial={message.references.map((r) => r.key)}
                sources={sources}
                decide={(result) => onDecide(message.id, result)}
              />
            )}
          </Fragment>
        ))}
      </Layout>
      <Layout flow="stack" className="gap-2 px-3 pt-1 pb-4 sm:px-5">
        {hasMissingSource && (
          <Layout flow="row" className="items-center justify-between gap-2">
            <Text role="alert" variant="meta">
              部分资料已变更或不可用
            </Text>
            <Button
              variant="ghost"
              onClick={() => setSelected(attachments.map(reference))}
            >
              移除失效引用
            </Button>
          </Layout>
        )}
        {reply && (
          <Layout
            flow="row"
            className="items-center gap-2 rounded-xl bg-muted pl-3"
          >
            <Text className="flex-1 truncate text-sm text-muted-foreground">
              回复 · {quoteText(reply.id)}
            </Text>
            <Button
              variant="ghost"
              size="icon-lg"
              aria-label="取消回复"
              onClick={() => setReplyId(undefined)}
            >
              <X aria-hidden />
            </Button>
          </Layout>
        )}
        {!!attachments.length && (
          <Layout
            flow="row"
            className="max-h-28 flex-wrap gap-1 overflow-auto p-1"
          >
            {attachments.map((item) => (
              <MaterialLink
                key={item.id}
                item={item}
                onRemove={() =>
                  setSelected(selected.filter((id) => id !== reference(item)))
                }
              />
            ))}
          </Layout>
        )}
        <Layout
          as="form"
          flow="row"
          className="items-end rounded-[26px] bg-muted p-1 focus-within:ring-1 focus-within:ring-ring"
          onSubmit={(event) => {
            event.preventDefault();
            send(Math.round(performance.timeOrigin + event.timeStamp));
          }}
        >
          {agent && (
            <MaterialPicker
              sources={[...available.values()]}
              selected={selected}
              onSelect={setSelected}
            />
          )}
          {groupAgents.length > 1 ? (
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-lg"
                  className="rounded-full"
                  aria-label="提及群内助手"
                >
                  <AtSign aria-hidden className="size-5" />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent
                align="start"
                onCloseAutoFocus={(event) => {
                  event.preventDefault();
                  input.current?.focus();
                }}
              >
                {groupAgents.map((member) => (
                  <DropdownMenuItem
                    key={member.handle}
                    onSelect={() => mention(member.handle)}
                  >
                    {'@' + member.handle}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuContent>
            </DropdownMenu>
          ) : (
            groupAgent && (
              <Button
                variant="ghost"
                size="icon-lg"
                type="button"
                className="rounded-full"
                aria-label={'提及 ' + groupAgent.name}
                onClick={() => mention(groupAgent.handle)}
              >
                <AtSign aria-hidden className="size-5" />
              </Button>
            )
          )}
          <Textarea
            ref={input}
            value={text}
            rows={1}
            maxLength={5000}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              if (
                e.key === 'Enter' &&
                !e.shiftKey &&
                !e.nativeEvent.isComposing &&
                e.nativeEvent.keyCode !== 229
              ) {
                e.preventDefault();
                if (!e.repeat) e.currentTarget.form?.requestSubmit();
              }
            }}
            aria-label="输入消息"
            placeholder={
              agent
                ? '问 ' + agent.name
                : groupAgents.length > 1
                  ? '提及群内助手提问'
                  : groupAgent
                    ? '@' + groupAgent.name + ' 提问'
                    : '输入消息'
            }
            className="max-h-32 min-h-11 min-w-0 flex-1 resize-none bg-transparent px-3 py-2.5 text-base hover:bg-transparent focus-visible:bg-transparent focus-visible:ring-0 focus-visible:ring-offset-0"
          />
          <Button
            aria-label="发送到本机会话"
            type="submit"
            disabled={disabled}
            size="icon-lg"
            className="rounded-full"
          >
            <ArrowUp aria-hidden className="size-5" />
          </Button>
        </Layout>
      </Layout>
    </Layout>
  );
}
