import { useEffect } from 'react'

import { useEditorStore } from './store'

/**
 * 草稿自动保存：有未保存更改时，在最后一次修改后 delayMs 毫秒触发保存。
 * - 保存中（saving）、冲突（conflict）、保存失败（error）时不自动重试；
 *   失败后再次修改会回到 idle 并重新调度。
 */
export function useAutosave(save: () => Promise<unknown>, delayMs: number): void {
  const dirty = useEditorStore((state) => state.dirty)
  const changeSeq = useEditorStore((state) => state.changeSeq)
  const saveState = useEditorStore((state) => state.saveState)
  const revision = useEditorStore((state) => state.revision)

  useEffect(() => {
    if (!dirty || revision === null || saveState !== 'idle') return
    const timer = window.setTimeout(() => {
      void save()
    }, delayMs)
    return () => window.clearTimeout(timer)
  }, [changeSeq, delayMs, dirty, revision, save, saveState])
}
