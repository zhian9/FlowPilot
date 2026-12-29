import { Loader2, Send } from 'lucide-react'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'

interface PublishDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  changelog: string
  onChangelogChange: (value: string) => void
  publishing: boolean
  error: string | null
  /** 当前线上版本号（首次发布为 null） */
  currentVersion: number | null
  onConfirm: () => void
}

/** 发布确认对话框：可选变更说明；发布前自动保存草稿并做完整校验，通过后生成不可变版本。 */
export function PublishDialog({
  open,
  onOpenChange,
  changelog,
  onChangelogChange,
  publishing,
  error,
  currentVersion,
  onConfirm,
}: PublishDialogProps) {
  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!publishing) onOpenChange(next)
      }}
    >
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>发布工作流</DialogTitle>
          <DialogDescription>
            {currentVersion !== null
              ? `当前线上版本为 v${currentVersion}；发布将生成新版本并替换线上版本。`
              : '发布将生成不可变版本，并把工作流开放给全站已登录用户运行。'}{' '}
            发布前会自动保存当前草稿并做完整校验，校验不通过无法发布。
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-1.5">
          <Label htmlFor="publish-changelog">
            变更说明 <span className="font-normal text-muted-foreground">（可选，≤500 字符）</span>
          </Label>
          <Textarea
            id="publish-changelog"
            data-testid="publish-changelog"
            value={changelog}
            onChange={(event) => onChangelogChange(event.target.value)}
            placeholder="例如：调整提示词与分支条件"
            maxLength={500}
            rows={3}
            disabled={publishing}
          />
        </div>

        {error ? (
          <div
            role="alert"
            className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm text-destructive"
            data-testid="publish-error"
          >
            {error}
          </div>
        ) : null}

        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)} disabled={publishing}>
            取消
          </Button>
          <Button type="button" onClick={onConfirm} disabled={publishing} data-testid="publish-confirm">
            {publishing ? <Loader2 className="animate-spin" /> : <Send />}
            {publishing ? '发布中…' : '确认发布'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
