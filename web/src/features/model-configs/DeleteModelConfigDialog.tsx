import { Loader2 } from 'lucide-react'

import type { ModelConfig } from '@/api'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'

interface DeleteModelConfigDialogProps {
  /** 待删除配置；为 null 时对话框关闭 */
  target: ModelConfig | null
  onOpenChange: (open: boolean) => void
  deleting: boolean
  /** 删除失败的提示（例如 40901 被知识库引用） */
  error: string | null
  onConfirm: () => void
}

/** 删除模型配置确认对话框。 */
export function DeleteModelConfigDialog({
  target,
  onOpenChange,
  deleting,
  error,
  onConfirm,
}: DeleteModelConfigDialogProps) {
  return (
    <Dialog
      open={target !== null}
      onOpenChange={(next) => {
        if (!deleting) onOpenChange(next)
      }}
    >
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>删除模型配置</DialogTitle>
          <DialogDescription>
            {target
              ? `确定删除模型配置「${target.name}」吗？删除后不可恢复；若该配置被知识库引用，将无法删除。`
              : ''}
          </DialogDescription>
        </DialogHeader>

        {error ? (
          <div
            role="alert"
            className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm text-destructive"
          >
            {error}
          </div>
        ) : null}

        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => onOpenChange(false)}
            disabled={deleting}
          >
            取消
          </Button>
          <Button
            type="button"
            variant="destructive"
            onClick={onConfirm}
            disabled={deleting}
            data-testid="delete-model-config-confirm"
          >
            {deleting ? <Loader2 className="animate-spin" /> : null}
            {deleting ? '删除中…' : '删除'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
