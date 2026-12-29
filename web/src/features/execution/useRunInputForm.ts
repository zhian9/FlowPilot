import { useCallback, useEffect, useMemo, useState } from 'react'

import type { StartInput } from '@/api'
import {
  createRunInputFormValues,
  validateRunInputForm,
  type RunInputErrors,
  type RunInputFormValue,
  type RunInputFormValues,
} from '@/features/workflow/definition'

/**
 * 运行输入表单状态 Hook：
 * 根据 StartInput[] 初始化表单值（带 default），校验并转换为提交给后端的 input 对象。
 * 当 inputs 结构变化（JSON 变化）时重置表单。
 */
export function useRunInputForm(inputs: StartInput[]) {
  const signature = useMemo(() => JSON.stringify(inputs), [inputs])

  const [values, setValues] = useState<RunInputFormValues>(() => createRunInputFormValues(inputs))
  const [errors, setErrors] = useState<RunInputErrors>({})

  useEffect(() => {
    // 仅在 inputs 定义发生变化时重置
    setValues(createRunInputFormValues(JSON.parse(signature) as StartInput[]))
    setErrors({})
  }, [signature])

  const setValue = useCallback((name: string, value: RunInputFormValue) => {
    setValues((prev) => ({ ...prev, [name]: value }))
    setErrors((prev) => {
      if (!(name in prev)) return prev
      const next = { ...prev }
      delete next[name]
      return next
    })
  }, [])

  const validate = useCallback((): Record<string, unknown> | null => {
    const result = validateRunInputForm(inputs, values)
    if (!result.ok) {
      setErrors(result.errors)
      return null
    }
    setErrors({})
    return result.input
  }, [inputs, values])

  const reset = useCallback(() => {
    setValues(createRunInputFormValues(inputs))
    setErrors({})
  }, [inputs])

  return { values, errors, setValue, validate, reset }
}
