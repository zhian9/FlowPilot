import { Loader2 } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { toast } from 'sonner'

import { getErrorMessage } from '@/api'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useAuthStore } from '@/stores/auth'

const USERNAME_PATTERN = /^[a-zA-Z0-9_]{4,32}$/

interface FieldErrors {
  username?: string
  nickname?: string
  password?: string
  confirmPassword?: string
}

export function RegisterPage() {
  const register = useAuthStore((state) => state.register)
  const navigate = useNavigate()

  const [username, setUsername] = useState('')
  const [nickname, setNickname] = useState('')
  const [password, setPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({})
  const [submitError, setSubmitError] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)

  const validate = (): boolean => {
    const errors: FieldErrors = {}
    const trimmedUsername = username.trim()
    if (!trimmedUsername) {
      errors.username = '请输入用户名'
    } else if (!USERNAME_PATTERN.test(trimmedUsername)) {
      errors.username = '用户名需为 4～32 位字母、数字或下划线'
    }

    const trimmedNickname = nickname.trim()
    if (trimmedNickname && (trimmedNickname.length < 1 || trimmedNickname.length > 64)) {
      errors.nickname = '昵称长度需为 1～64 个字符'
    }

    if (!password) {
      errors.password = '请输入密码'
    } else if (password.length < 8 || password.length > 64) {
      errors.password = '密码长度需为 8～64 位'
    }

    if (!confirmPassword) {
      errors.confirmPassword = '请再次输入密码'
    } else if (confirmPassword !== password) {
      errors.confirmPassword = '两次输入的密码不一致'
    }

    setFieldErrors(errors)
    return Object.keys(errors).length === 0
  }

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (submitting) return
    setSubmitError(null)
    if (!validate()) return

    setSubmitting(true)
    try {
      const trimmedNickname = nickname.trim()
      await register({
        username: username.trim(),
        password,
        ...(trimmedNickname ? { nickname: trimmedNickname } : {}),
      })
      toast.success('注册成功，已自动登录')
      navigate('/workflows', { replace: true })
    } catch (error) {
      setSubmitError(getErrorMessage(error, '注册失败，请稍后重试'))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-lg">注册</CardTitle>
        <CardDescription>创建 FlowPilot 账号，注册后将自动登录。</CardDescription>
      </CardHeader>
      <CardContent>
        <form className="space-y-4" onSubmit={(event) => void handleSubmit(event)} noValidate>
          <div className="space-y-2">
            <Label htmlFor="register-username">用户名</Label>
            <Input
              id="register-username"
              name="username"
              autoComplete="username"
              placeholder="4～32 位字母、数字或下划线"
              value={username}
              onChange={(event) => setUsername(event.target.value)}
              aria-invalid={Boolean(fieldErrors.username)}
              disabled={submitting}
            />
            {fieldErrors.username ? (
              <p className="text-xs text-destructive">{fieldErrors.username}</p>
            ) : null}
          </div>

          <div className="space-y-2">
            <Label htmlFor="register-nickname">
              昵称 <span className="font-normal text-muted-foreground">（可选）</span>
            </Label>
            <Input
              id="register-nickname"
              name="nickname"
              autoComplete="nickname"
              placeholder="缺省与用户名相同"
              value={nickname}
              onChange={(event) => setNickname(event.target.value)}
              aria-invalid={Boolean(fieldErrors.nickname)}
              disabled={submitting}
            />
            {fieldErrors.nickname ? (
              <p className="text-xs text-destructive">{fieldErrors.nickname}</p>
            ) : null}
          </div>

          <div className="space-y-2">
            <Label htmlFor="register-password">密码</Label>
            <Input
              id="register-password"
              name="password"
              type="password"
              autoComplete="new-password"
              placeholder="8～64 位"
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              aria-invalid={Boolean(fieldErrors.password)}
              disabled={submitting}
            />
            {fieldErrors.password ? (
              <p className="text-xs text-destructive">{fieldErrors.password}</p>
            ) : null}
          </div>

          <div className="space-y-2">
            <Label htmlFor="register-confirm-password">确认密码</Label>
            <Input
              id="register-confirm-password"
              name="confirmPassword"
              type="password"
              autoComplete="new-password"
              placeholder="再次输入密码"
              value={confirmPassword}
              onChange={(event) => setConfirmPassword(event.target.value)}
              aria-invalid={Boolean(fieldErrors.confirmPassword)}
              disabled={submitting}
            />
            {fieldErrors.confirmPassword ? (
              <p className="text-xs text-destructive">{fieldErrors.confirmPassword}</p>
            ) : null}
          </div>

          {submitError ? (
            <div
              role="alert"
              className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm text-destructive"
            >
              {submitError}
            </div>
          ) : null}

          <Button type="submit" className="w-full" disabled={submitting}>
            {submitting ? <Loader2 className="animate-spin" /> : null}
            {submitting ? '注册中…' : '注册并登录'}
          </Button>
        </form>

        <p className="mt-4 text-center text-sm text-muted-foreground">
          已有账号？{' '}
          <Link to="/login" className="font-medium text-primary hover:underline">
            登录
          </Link>
        </p>
      </CardContent>
    </Card>
  )
}
