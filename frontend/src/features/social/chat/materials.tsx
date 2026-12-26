import {useState} from 'react';
import Link from 'next/link';
import {BookOpen, FileText, X} from 'lucide-react';
import {Layout} from '@/components/layout/layout';
import {Heading, Text} from '@/components/layout/typography';
import {Button} from '@/components/ui/button';
import {Checkbox} from '@/components/ui/checkbox';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog';
import {Label} from '@/components/ui/label';
import {useSocial, type Material} from '@/features/social/context';

// Keep old messages tied to the selected revision, even if a note is edited.
export function reference(item: Material) {
  return JSON.stringify([item.id, item.updatedAt ?? null]);
}

export function MaterialLink({
  item,
  onRemove,
}: {
  item: Material;
  onRemove?: () => void;
}) {
  return (
    <Layout
      flow="row"
      className="min-w-0 max-w-full items-center rounded-2xl border border-border bg-background text-foreground"
    >
      <Dialog>
        <DialogTrigger asChild>
          <Button
            variant="ghost"
            className="min-w-0 flex-1 shrink justify-start rounded-2xl px-3"
          >
            <FileText aria-hidden />
            <Text className="truncate">{item.title}</Text>
          </Button>
        </DialogTrigger>
        <DialogContent className="max-h-[85dvh] grid-cols-1 rounded-2xl">
          <DialogHeader>
            <DialogTitle className="wrap-anywhere">{item.title}</DialogTitle>
            <DialogDescription>{item.author ?? '本机资料'}</DialogDescription>
          </DialogHeader>
          <Text
            as="p"
            className="max-h-[48dvh] overflow-auto text-[15px]/7 wrap-anywhere whitespace-pre-wrap"
          >
            {item.text}
          </Text>
          {item.url?.startsWith('/?post=') && (
            <Link
              href={item.url}
              className="w-fit underline underline-offset-4"
            >
              查看原帖
            </Link>
          )}
        </DialogContent>
      </Dialog>
      {onRemove && (
        <Button
          variant="ghost"
          size="icon-lg"
          className="rounded-full"
          onClick={onRemove}
          aria-label={'移除 ' + item.title}
        >
          <X aria-hidden />
        </Button>
      )}
    </Layout>
  );
}

export function MaterialPicker({
  sources,
  selected,
  onSelect,
}: {
  sources: Material[];
  selected: string[];
  onSelect: (ids: string[]) => void;
}) {
  const {go} = useSocial();
  const [open, setOpen] = useState(false);
  const [checked, setChecked] = useState<string[]>([]);
  const [compare, setCompare] = useState(false);
  const picked = sources.filter((source) =>
    checked.includes(reference(source)),
  );
  const comparing = compare && picked.length === 2;
  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        setChecked(selected);
        setCompare(false);
      }}
    >
      <DialogTrigger asChild>
        <Button
          variant="ghost"
          size="icon-lg"
          className="rounded-full"
          aria-label="选择资料"
        >
          <BookOpen aria-hidden className="size-5" strokeWidth={1.7} />
        </Button>
      </DialogTrigger>
      <DialogContent className="max-h-[85dvh] grid-cols-1 grid-rows-[auto_minmax(0,1fr)_auto] rounded-2xl px-5">
        <DialogHeader>
          <DialogTitle>{comparing ? '原文对照' : '选择资料'}</DialogTitle>
          <DialogDescription>
            {comparing
              ? '仅展示原文，未调用模型。'
              : '可在本机引用收藏、笔记或文件。'}
          </DialogDescription>
        </DialogHeader>
        <Layout className="min-h-0 overflow-y-auto">
          {comparing ? (
            <Layout flow="grid" className="gap-4 sm:grid-cols-2">
              {picked.map((item) => (
                <Layout key={item.id} flow="stack" className="min-w-0 gap-1">
                  <Heading level={3} className="font-semibold wrap-anywhere">
                    {item.title}
                  </Heading>
                  <Text variant="meta">{item.text.length} 个字符</Text>
                  <Text
                    as="p"
                    className="text-sm/6 wrap-anywhere whitespace-pre-wrap"
                  >
                    {item.text}
                  </Text>
                </Layout>
              ))}
            </Layout>
          ) : (
            sources.map((item) => {
              const id = reference(item);
              return (
                <Label
                  key={id}
                  className="min-h-14 cursor-pointer gap-3 rounded-xl px-2 py-2 hover:bg-muted"
                >
                  <Checkbox
                    checked={checked.includes(id)}
                    onCheckedChange={(next) =>
                      setChecked(
                        next
                          ? [...checked, id]
                          : checked.filter((value) => value !== id),
                      )
                    }
                  />
                  <Text className="min-w-0">
                    <Text className="block truncate text-[15px]/6">
                      {item.title}
                    </Text>
                    <Text className="block truncate text-xs/5 font-normal text-muted-foreground">
                      {item.author ??
                        (item.kind === 'file'
                          ? '文件'
                          : item.kind === 'note'
                            ? '笔记'
                            : '本机资料')}
                    </Text>
                  </Text>
                </Label>
              );
            })
          )}
          {!sources.length && (
            <Text as="p" className="py-5 text-center text-muted-foreground">
              知识库暂无资料
            </Text>
          )}
        </Layout>
        <DialogFooter>
          {picked.length === 2 && (
            <Button
              variant="outline"
              className="rounded-full"
              onClick={() => setCompare(!compare)}
            >
              {comparing ? '返回选择' : '对照原文'}
            </Button>
          )}
          {sources.length ? (
            <Button
              className="rounded-full"
              onClick={() => {
                onSelect(picked.map(reference));
                setOpen(false);
              }}
            >
              {picked.length ? '引用 ' + picked.length + ' 份资料' : '完成'}
            </Button>
          ) : (
            <Button className="rounded-full" onClick={() => go('knowledge')}>
              前往知识库
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
