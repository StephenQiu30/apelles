import {useState} from 'react';
import {isAxiosError} from 'axios';
import {toast} from 'sonner';
import {Layout} from '@/components/layout/layout';
import {Text} from '@/components/layout/typography';
import {Button} from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import {Textarea} from '@/components/ui/textarea';
import {communityCreateReport} from '@/services/generated/api/community';
import type {Post} from './model';

function reportError(error: unknown) {
  const status = isAxiosError(error) && error.response?.status;
  if (status === 401) return '登录已过期，请重新登录后再举报';
  if (status === 403) return '举报权限不足，请确认账户已验证';
  if (status === 404 || status === 410) return '此内容已不可用';
  return '举报失败，请稍后重试';
}

export function ReportDialog({post, close}: {post: Post; close: () => void}) {
  const [reason, setReason] = useState('');
  const [error, setError] = useState('');
  const [sending, setSending] = useState(false);
  const targetId = post.parent ? post.id.split('~')[1] : post.id;
  async function submit() {
    if (sending || !reason.trim() || !targetId) return;
    setError('');
    setSending(true);
    try {
      const report = await communityCreateReport({
        targetId,
        targetType: post.parent ? 'comment' : 'post',
        reason: reason.trim(),
      });
      if (!report.id) throw Error('未返回举报记录');
      toast('举报已提交');
      close();
    } catch (cause) {
      setError(reportError(cause));
    } finally {
      setSending(false);
    }
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !sending) close();
      }}
    >
      <DialogContent
        showCloseButton={!sending}
        className="max-h-[85dvh] overflow-y-auto rounded-2xl"
      >
        <DialogHeader>
          <DialogTitle>{post.parent ? '举报回复' : '举报帖子'}</DialogTitle>
          <DialogDescription>请说明这条内容存在的问题。</DialogDescription>
        </DialogHeader>
        <Layout
          as="form"
          flow="stack"
          className="gap-3"
          onSubmit={(event) => {
            event.preventDefault();
            void submit();
          }}
        >
          <Textarea
            aria-label="举报原因"
            placeholder="填写举报原因"
            value={reason}
            disabled={sending}
            required
            maxLength={500}
            className="max-h-[32dvh] resize-none"
            onChange={(event) => {
              setReason(event.target.value);
              setError('');
            }}
          />
          {error && (
            <Text role="alert" className="text-sm">
              {error}
            </Text>
          )}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={sending}
              onClick={close}
            >
              取消
            </Button>
            <Button
              type="submit"
              disabled={sending || !reason.trim() || !targetId}
            >
              {sending ? '正在提交…' : '提交举报'}
            </Button>
          </DialogFooter>
        </Layout>
      </DialogContent>
    </Dialog>
  );
}
