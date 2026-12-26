'use client';

import {useRef, useState} from 'react';
import {
  ArrowLeft,
  Bookmark,
  FileText,
  Folder,
  FolderPlus,
  Library,
  NotebookPen,
  Plus,
  Search,
  Upload,
  X,
} from 'lucide-react';
import {toast} from 'sonner';
import {Layout} from '@/components/layout/layout';
import {Text} from '@/components/layout/typography';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog';
import {Button} from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import {Empty, EmptyHeader, EmptyTitle} from '@/components/ui/empty';
import {Input} from '@/components/ui/input';
import {
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupInput,
} from '@/components/ui/input-group';
import {Tabs, TabsContent, TabsList, TabsTrigger} from '@/components/ui/tabs';
import {
  useLocalState,
  useSocial,
  type Material,
} from '@/features/social/context';
import {CollectionForm} from './collection';
import {CollectionRow, MaterialRow} from './entries';
import {
  matches,
  readTextFile,
  type CollectionAction,
  type Draft,
} from './library';
import {MaterialEditor, MaterialPreview} from './material_dialog';

const tabs = [
  {label: '最近', icon: Library, empty: '还没有保存的内容'},
  {label: '收藏', icon: Bookmark, empty: '还没有收藏帖子'},
  {label: '笔记', icon: NotebookPen, empty: '还没有笔记'},
  {label: '文件', icon: FileText, empty: '还没有导入文件'},
  {label: '集合', icon: Folder, empty: '还没有集合'},
];

type Panel =
  | {type: 'edit'; draft: Draft}
  | {type: 'view'; id: string; isBookmark: boolean}
  | {type: 'collection'; previous?: string};

interface Confirmation {
  title: string;
  description: string;
  action: string;
  confirm: () => void;
}

export function SocialKnowledge() {
  const {
    materials,
    setMaterials,
    bookmarks,
    setBookmark,
    bookmarksLoading,
    bookmarksFailed,
    retryBookmarks,
    go,
  } = useSocial();
  const [folders, setFolders] = useLocalState<string[]>(
    'knowledge-collections',
    [],
  );
  const [tab, setTab] = useState('最近');
  const [folder, setFolder] = useState('');
  const [input, setInput] = useState('');
  const [panel, setPanel] = useState<Panel | null>(null);
  const [confirm, setConfirm] = useState<Confirmation | null>(null);
  const [dirty, setDirty] = useState(false);
  const filePicker = useRef<HTMLInputElement>(null);
  const returnFocus = useRef<HTMLElement | null>(null);
  const search = useRef<HTMLInputElement>(null);

  function restoreFocus(event: Event) {
    const target = returnFocus.current;
    event.preventDefault();
    if (target?.isConnected && !target.matches(':disabled')) target.focus();
    else search.current?.focus();
  }
  const [reading, setReading] = useState(false);
  const collections = Array.from(
    new Set(
      [...folders, ...materials.map((item) => item.collection)].filter(
        (name): name is string =>
          typeof name === 'string' && Boolean(name.trim()),
      ),
    ),
  );
  const query = input.trim().toLocaleLowerCase();
  const current = tabs.find((entry) => entry.label === tab) ?? tabs[0];
  const activeFolder =
    tab === '集合' && collections.includes(folder) ? folder : '';
  const showFolders = tab === '集合' && !activeFolder;
  const matchingFolders = collections.filter((name) =>
    name.toLocaleLowerCase().includes(query),
  );
  const entries = [
    ...bookmarks.map((item) => ({item, isBookmark: true})),
    ...materials.map((item) => ({item, isBookmark: false})),
  ]
    .filter(({item, isBookmark}) => {
      if (showFolders || (query && !matches(item, query))) return false;
      if (tab === '收藏') return isBookmark;
      if (tab === '文件') return !isBookmark && item.kind === 'file';
      if (tab === '笔记') return !isBookmark && item.kind !== 'file';
      if (activeFolder) return !isBookmark && item.collection === activeFolder;
      return true;
    })
    .sort((a, b) => (b.item.updatedAt ?? 0) - (a.item.updatedAt ?? 0));
  const empty = showFolders
    ? !matchingFolders.length
    : !entries.length &&
      !(
        (tab === '最近' || tab === '收藏') &&
        (bookmarksFailed || bookmarksLoading)
      );
  const preview =
    panel?.type === 'view'
      ? (panel.isBookmark ? bookmarks : materials).find(
          (item) => item.id === panel.id,
        )
      : undefined;

  function changeTab(next: string, name = '') {
    setTab(next);
    setFolder(name);
    setInput('');
  }

  function edit(draft: Draft) {
    setDirty(false);
    setPanel({type: 'edit', draft});
  }

  function dismiss() {
    if (panel?.type === 'edit' && dirty) {
      setConfirm({
        title: '放弃未保存的修改？',
        description: '关闭后无法恢复这次修改。',
        action: '放弃修改',
        confirm: () => setPanel(null),
      });
    } else {
      setPanel(null);
    }
  }

  function saveMaterial(item: Material) {
    if (
      !setMaterials((items) => [
        item,
        ...items.filter((old) => old.id !== item.id),
      ])
    )
      return;
    const name = item.collection;
    if (name && !collections.includes(name)) {
      setFolders((names) => (names.includes(name) ? names : [name, ...names]));
    }
    setPanel(null);
    if (activeFolder && item.collection === activeFolder)
      changeTab('集合', activeFolder);
    else if (tab !== '最近') changeTab(item.kind === 'file' ? '文件' : '笔记');
    else setInput('');
  }

  function saveCollection({name, previous}: CollectionAction) {
    if (
      !setFolders(
        previous
          ? collections.map((old) => (old === previous ? name : old))
          : [name, ...collections],
      )
    )
      return;
    if (
      previous &&
      !setMaterials((items) =>
        items.map((item) =>
          item.collection === previous ? {...item, collection: name} : item,
        ),
      )
    )
      return;
    setPanel(null);
    changeTab('集合', name);
  }

  function deleteCollection(name: string) {
    setConfirm({
      title: '删除这个集合？',
      description: '笔记和文件将保留在知识库中。',
      action: '删除集合',
      confirm: () => {
        if (
          !setMaterials((items) =>
            items.map((item) =>
              item.collection === name
                ? {...item, collection: undefined}
                : item,
            ),
          )
        )
          return;
        setFolders((names) => names.filter((old) => old !== name));
      },
    });
  }

  function removeItem(item: Material, isBookmark: boolean) {
    if (isBookmark) {
      void setBookmark(item, false);
      return;
    }
    setConfirm({
      title: item.kind === 'file' ? '删除文件？' : '删除笔记？',
      description: '本机内容将被删除，无法恢复。',
      action: '删除',
      confirm: () =>
        setMaterials((items) => items.filter((old) => old.id !== item.id)),
    });
  }

  async function importFile(file: File) {
    setReading(true);
    try {
      edit({file: await readTextFile(file)});
    } catch (error) {
      toast.error(error instanceof Error ? error.message : '无法读取此文件');
    } finally {
      setReading(false);
    }
  }

  function emptyAction() {
    if (query)
      return (
        <Button
          variant="outline"
          className="rounded-full"
          onClick={() => setInput('')}
        >
          清除搜索
        </Button>
      );
    if (tab === '收藏')
      return (
        <Button
          variant="outline"
          className="rounded-full"
          onClick={() => go('home')}
        >
          浏览首页
        </Button>
      );
    if (showFolders)
      return (
        <Button
          variant="outline"
          className="rounded-full"
          onClick={() => setPanel({type: 'collection'})}
        >
          新建集合
        </Button>
      );
    if (tab === '文件')
      return (
        <Button
          variant="outline"
          className="rounded-full"
          disabled={reading}
          onClick={() => filePicker.current?.click()}
        >
          导入文本文件
        </Button>
      );
    return (
      <Button
        variant="outline"
        className="rounded-full"
        onClick={() => edit({})}
      >
        新建笔记
      </Button>
    );
  }

  return (
    <Layout
      as="section"
      aria-label="个人知识库"
      className="min-w-0 pb-8"
      onFocusCapture={(event) => {
        if (event.currentTarget.contains(event.target))
          returnFocus.current = event.target;
      }}
    >
      <Layout flow="row" className="items-center gap-3 px-4 py-4 sm:px-6">
        <InputGroup className="min-w-0 flex-1 rounded-xl">
          <InputGroupAddon>
            <Search aria-hidden />
          </InputGroupAddon>
          <InputGroupInput
            ref={search}
            aria-label="搜索知识库"
            placeholder={
              activeFolder
                ? '搜索当前集合'
                : tab === '最近'
                  ? '搜索知识库'
                  : '搜索' + tab
            }
            value={input}
            onChange={(event) => setInput(event.target.value)}
          />
          {input && (
            <InputGroupAddon align="inline-end">
              <InputGroupButton
                size="icon-sm"
                className="size-11"
                aria-label="清除搜索"
                onClick={() => setInput('')}
              >
                <X aria-hidden />
              </InputGroupButton>
            </InputGroupAddon>
          )}
        </InputGroup>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button className="rounded-full" disabled={reading}>
              <Plus aria-hidden />
              新建
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuItem className="min-h-11" onSelect={() => edit({})}>
              <NotebookPen aria-hidden />
              新建笔记
            </DropdownMenuItem>
            <DropdownMenuItem
              className="min-h-11"
              onSelect={() => setPanel({type: 'collection'})}
            >
              <FolderPlus aria-hidden />
              新建集合
            </DropdownMenuItem>
            <DropdownMenuItem
              className="min-h-11"
              onSelect={() => filePicker.current?.click()}
            >
              <Upload aria-hidden />
              导入文本文件
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
        <Input
          ref={filePicker}
          type="file"
          className="hidden"
          aria-label="导入 TXT 或 Markdown 文件"
          accept=".md,.txt,.markdown"
          onChange={(event) => {
            const file = event.target.files?.[0];
            event.target.value = '';
            if (file) void importFile(file);
          }}
        />
      </Layout>
      <Tabs value={tab} onValueChange={changeTab} className="gap-0">
        <TabsList
          variant="line"
          aria-label="资料分类"
          className="w-full border-b p-0 group-data-horizontal/tabs:h-12"
        >
          {tabs.map(({label}) => (
            <TabsTrigger
              key={label}
              value={label}
              className="group-data-horizontal/tabs:after:bottom-0"
            >
              {label}
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value={tab}>
          {(tab === '最近' || tab === '收藏') &&
            (bookmarksFailed || bookmarksLoading) && (
              <Layout
                role="status"
                className="px-4 py-3 text-center text-sm text-muted-foreground"
              >
                {bookmarksLoading ? (
                  '正在读取收藏…'
                ) : (
                  <Button variant="ghost" onClick={retryBookmarks}>
                    部分收藏读取失败，点击重试
                  </Button>
                )}
              </Layout>
            )}
          {activeFolder && (
            <Button
              variant="ghost"
              className="mt-2 ml-3 max-w-[90%] rounded-full"
              onClick={() => changeTab('集合')}
            >
              <ArrowLeft aria-hidden />
              <Text className="truncate">{activeFolder}</Text>
            </Button>
          )}
          {empty ? (
            <Empty className="min-h-72 gap-5 py-16">
              <EmptyHeader>
                <current.icon
                  aria-hidden
                  className="mb-2 size-8 stroke-[1.5] text-muted-foreground"
                />
                <EmptyTitle>
                  {query
                    ? '没有匹配的内容'
                    : activeFolder
                      ? '集合中还没有资料'
                      : current.empty}
                </EmptyTitle>
              </EmptyHeader>
              {emptyAction()}
            </Empty>
          ) : (
            <Layout className="divide-y divide-border/70">
              {showFolders
                ? matchingFolders.map((name) => (
                    <CollectionRow
                      key={name}
                      name={name}
                      count={
                        materials.filter((entry) => entry.collection === name)
                          .length
                      }
                      onOpen={() => changeTab('集合', name)}
                      onEdit={() =>
                        setPanel({type: 'collection', previous: name})
                      }
                      onRemove={() => deleteCollection(name)}
                    />
                  ))
                : entries.map(({item, isBookmark}) => (
                    <MaterialRow
                      key={(isBookmark ? 'bookmark:' : 'material:') + item.id}
                      item={item}
                      isBookmark={isBookmark}
                      onOpen={() =>
                        setPanel({type: 'view', id: item.id, isBookmark})
                      }
                      onEdit={edit}
                      onRemove={() => removeItem(item, isBookmark)}
                    />
                  ))}
            </Layout>
          )}
        </TabsContent>
      </Tabs>
      <Dialog
        open={Boolean(panel)}
        onOpenChange={(open) => {
          if (!open) dismiss();
        }}
      >
        <DialogContent
          onCloseAutoFocus={restoreFocus}
          className="max-h-[90dvh] grid-cols-[minmax(0,1fr)] overflow-y-auto rounded-2xl p-4 sm:p-6"
        >
          {panel?.type === 'collection' && (
            <CollectionForm
              collections={collections}
              previous={panel.previous}
              onSave={saveCollection}
            />
          )}
          {panel?.type === 'edit' && (
            <MaterialEditor
              draft={panel.draft}
              collections={collections}
              initialFolder={activeFolder}
              onDirty={() => setDirty(true)}
              onSave={saveMaterial}
            />
          )}
          {panel?.type === 'view' &&
            (preview ? (
              <MaterialPreview
                item={preview}
                isBookmark={panel.isBookmark}
                onEdit={edit}
              />
            ) : (
              <DialogHeader>
                <DialogTitle>资料已移除</DialogTitle>
              </DialogHeader>
            ))}
        </DialogContent>
      </Dialog>
      <AlertDialog
        open={Boolean(confirm)}
        onOpenChange={(open) => {
          if (!open) setConfirm(null);
        }}
      >
        <AlertDialogContent onCloseAutoFocus={panel ? undefined : restoreFocus}>
          <AlertDialogHeader>
            <AlertDialogTitle>{confirm?.title}</AlertDialogTitle>
            <AlertDialogDescription>
              {confirm?.description}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>取消</AlertDialogCancel>
            <AlertDialogAction onClick={confirm?.confirm}>
              {confirm?.action}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Layout>
  );
}
