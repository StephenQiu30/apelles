import {useRef, useState} from 'react';
import Image from 'next/image';
import {AtSign, ImagePlus, X} from 'lucide-react';
import {toast} from 'sonner';
import {Layout} from '@/components/layout/layout';
import {Text} from '@/components/layout/typography';
import {Button} from '@/components/ui/button';
import {Input} from '@/components/ui/input';
import {Textarea} from '@/components/ui/textarea';
import {
  Dialog,
  DialogContent,
  DialogTitle,
  DialogDescription,
} from '@/components/ui/dialog';
import {
  DropdownMenu,
  DropdownMenuTrigger,
  DropdownMenuContent,
  DropdownMenuItem,
} from '@/components/ui/dropdown-menu';
import {useLocalState} from '@/features/social/context';
import {AgentAvatar, AgentMark, agents} from '@/features/social/identity';
import {Portrait} from './author';
import type {ComposerTarget, Person, Photo, Post} from './model';

interface ComposerProps {
  self: Person;
  target?: ComposerTarget;
  author?: Person;
  onClose: () => void;
  live: boolean;
  onPublish: (post: Post) => Promise<void>;
}

export function Composer({
  self,
  target,
  author,
  onClose,
  onPublish,
  live,
}: ComposerProps) {
  const isReply = target?.kind === 'reply';
  const storageKey =
    (live ? 'server-' : 'local-') +
    (target ? target.kind + '-' + target.post.id : 'post');
  const [sending, setSending] = useState(false);
  const last = useRef<Post | null>(null);
  const requireSummary = live && !isReply;
  const [storedSummary, saveSummary] = useLocalState(
    'feed-summary-' + storageKey,
    '',
  );
  const [unsavedSummary, setUnsavedSummary] = useState<string>();
  const summary = unsavedSummary ?? storedSummary;
  const [draft, saveDraft] = useLocalState('feed-draft-' + storageKey, '');
  const [unsaved, setUnsaved] = useState<string>();
  const text = unsaved ?? draft;
  function setText(value: string) {
    if (unsaved !== undefined || !saveDraft(value)) setUnsaved(value);
  }
  const [photo, setPhoto] = useState<Photo>();
  const [reading, setReading] = useState(false);
  const input = useRef<HTMLTextAreaElement>(null);
  const upload = useRef<HTMLInputElement>(null);
  const ready =
    Boolean(text.trim() || photo) &&
    (!requireSummary || Boolean(summary.trim())) &&
    !reading &&
    !sending;
  function addPhoto(file: File) {
    if (
      !['image/jpeg', 'image/png', 'image/webp'].includes(file.type) ||
      file.size > 1024 * 1024
    ) {
      toast.error('请选择小于 1 MB 的 JPG、PNG 或 WebP 图片');
      return;
    }
    const reader = new FileReader();
    setReading(true);
    reader.onload = () => {
      if (typeof reader.result === 'string')
        setPhoto({src: reader.result, alt: file.name});
    };
    reader.onerror = () => toast.error('图片读取失败，请重试');
    reader.onloadend = () => setReading(false);
    reader.readAsDataURL(file);
  }
  async function publish() {
    if (!ready) return;
    const post: Post = {
      id:
        last.current?.text === text.trim() &&
        last.current.publicSummary ===
          (requireSummary ? summary.trim() : undefined)
          ? last.current.id
          : crypto.randomUUID(),
      author: 'me',
      text: text.trim(),
      publicSummary: requireSummary ? summary.trim() : undefined,
      time: new Date().toLocaleString('zh-CN', {
        month: 'numeric',
        day: 'numeric',
        hour: '2-digit',
        minute: '2-digit',
        hour12: false,
      }),
      photo,
      ...(target &&
        (isReply ? {parent: target.post.id} : {quote: target.post.id})),
    };
    last.current = post;
    setSending(true);
    try {
      await onPublish(post);
      saveDraft('');
      if (requireSummary) saveSummary('');
      onClose();
    } catch {
      toast.error('发送失败，已保留草稿，请重试');
    } finally {
      setSending(false);
    }
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!sending && !open) onClose();
      }}
    >
      <DialogContent
        showCloseButton={!sending}
        className="max-h-[85dvh] overflow-y-auto rounded-2xl px-5 py-5"
        onOpenAutoFocus={(event) => {
          if (!requireSummary) {
            event.preventDefault();
            input.current?.focus();
          }
        }}
      >
        <DialogTitle className="text-center text-base font-semibold">
          {isReply ? '回复' : target ? '引用帖子' : '新帖子'}
        </DialogTitle>
        <DialogDescription className="sr-only">
          {live ? '发布到公开社区' : '本次内容仅保存在此设备上。'}
        </DialogDescription>
        {target && author && (
          <Layout className="rounded-xl border p-3">
            <Text className="text-sm font-semibold">{author.name}</Text>
            <Text
              as="p"
              className="line-clamp-3 text-sm/6 break-words text-muted-foreground"
            >
              {target.post.text || target.post.photo?.alt}
            </Text>
          </Layout>
        )}
        <Layout flow="row" className="gap-3">
          <Portrait person={self} />
          <Layout className="min-w-0 flex-1">
            <Text as="p" className="font-semibold">
              {self.name}
            </Text>
            {requireSummary && (
              <Input
                aria-label="公开摘要"
                placeholder="公开摘要 · 列表和访客可见"
                maxLength={180}
                className="h-11 rounded-none border-0 border-b bg-transparent p-0 shadow-none focus-visible:ring-0"
                disabled={sending}
                required
                value={summary}
                onChange={(event) => {
                  const next = event.target.value;
                  if (unsavedSummary !== undefined || !saveSummary(next))
                    setUnsavedSummary(next);
                }}
              />
            )}
            <Textarea
              disabled={sending}
              ref={input}
              maxLength={2000}
              aria-label={isReply ? '回复内容' : '帖子内容'}
              value={text}
              onChange={(e) => setText(e.target.value)}
              onKeyDown={(e) => {
                if (
                  !e.nativeEvent.isComposing &&
                  e.key === 'Enter' &&
                  (e.ctrlKey || e.metaKey)
                ) {
                  e.preventDefault();
                  publish();
                }
              }}
              placeholder={
                isReply
                  ? '写下回复…'
                  : requireSummary
                    ? '正文 · 登录后可见'
                    : '分享你的想法…'
              }
              className="max-h-[36dvh] resize-none break-words bg-transparent px-0 pt-1 text-[15px] hover:bg-transparent focus-visible:bg-transparent focus-visible:ring-0"
            />
            {photo && (
              <Layout className="relative mt-1 mb-3">
                <Image
                  alt={photo.alt}
                  src={photo.src}
                  width={420}
                  height={280}
                  unoptimized
                  className="max-h-56 w-auto rounded-xl object-contain"
                />
                <Button
                  variant="secondary"
                  className="absolute top-1 right-1 rounded-full"
                  size="icon"
                  aria-label="移除图片"
                  onClick={() => setPhoto(undefined)}
                >
                  <X />
                </Button>
              </Layout>
            )}
            <Layout flow="row" className="-ml-3 items-center">
              {!live && (
                <Input
                  className="hidden"
                  ref={upload}
                  type="file"
                  accept="image/png,image/jpeg,image/webp"
                  aria-label="上传图片"
                  onChange={(event) => {
                    const file = event.target.files?.[0];
                    if (file) addPhoto(file);
                    event.target.value = '';
                  }}
                />
              )}
              {!live && (
                <Button
                  variant="ghost"
                  size="icon"
                  type="button"
                  aria-label="添加图片"
                  title="添加图片"
                  disabled={reading}
                  onClick={() => upload.current?.click()}
                >
                  <ImagePlus className="size-5" />
                </Button>
              )}
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button variant="ghost" size="icon" aria-label="提及官方助手">
                    <AtSign className="size-5" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent
                  onCloseAutoFocus={(e) => {
                    e.preventDefault();
                    input.current?.focus();
                  }}
                >
                  {agents.map((agent) => (
                    <DropdownMenuItem
                      className="py-1.5"
                      key={agent.handle}
                      disabled={text.length + agent.handle.length + 3 > 2000}
                      onSelect={() =>
                        setText(
                          text +
                            (text && !text.endsWith(' ') ? ' ' : '') +
                            '@' +
                            agent.handle +
                            ' ',
                        )
                      }
                    >
                      <AgentAvatar handle={agent.handle} className="size-8" />
                      {agent.name}
                      <AgentMark />
                    </DropdownMenuItem>
                  ))}
                </DropdownMenuContent>
              </DropdownMenu>
              {text.length > 1800 && (
                <Text variant="meta" className="ml-auto">
                  {text.length}/2000
                </Text>
              )}
            </Layout>
          </Layout>
        </Layout>
        <Layout flow="row" className="items-center justify-between gap-3">
          <Text variant="meta">
            {live ? (isReply ? '公开回复' : '发布到社区') : '仅在本机可见'}
            {unsaved !== undefined && ' · 草稿未保存'}
          </Text>
          <Button
            onClick={publish}
            disabled={!ready}
            className="rounded-full px-6"
          >
            {sending ? '发送中…' : isReply ? '回复' : '发布'}
          </Button>
        </Layout>
      </DialogContent>
    </Dialog>
  );
}
