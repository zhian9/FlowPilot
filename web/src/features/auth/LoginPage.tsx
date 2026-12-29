import { Loader2 } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import { toast } from 'sonner'

import { getErrorMessage } from '@/api'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { IS_MOCK_ENABLED, MOCK_DEMO_ACCOUNT } from '@/lib/env'
import { resolveRedirectTarget } from '@/router/guards'
import { useAuthStore } from '@/stores/auth'

interface FieldErrors {
  username?: string
  password?: string
}

export function LoginPage() {
  const login = useAuthStore((state) => state.login)
  const navigate = useNavigate()
  const location = useLocation()

  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({})
  const [submitError, setSubmitError] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)

  const validate = (): boolean => {
    const errors: FieldErrors = {}
    if (!username.trim()) {
      errors.username = '请输入用户名'
    }
    if (!password) {
      errors.password = '请输入密码'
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
      await login({ username: username.trim(), password })
      toast.success('登录成功')
      navigate(resolveRedirectTarget(location.state), { replace: true })
    } catch (error) {
      setSubmitError(getErrorMessage(error, '登录失败，请稍后重试'))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-lg">登录</CardTitle>
        <CardDescription>使用账号密码登录，开始编排你的 AI 工作流。</CardDescription>
      </CardHeader>
      <CardContent>
        <form className="space-y-4" onSubmit={(event) => void handleSubmit(event)} noValidate>
          <div className="space-y-2">
            <Label htmlFor="login-username">用户名</Label>
            <Input
              id="login-username"
              name="username"
              autoComplete="username"
              placeholder="请输入用户名"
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
            <Label htmlFor="login-password">密码</Label>
            <Input
              id="login-password"
              name="password"
              type="password"
              autoComplete="current-password"
              placeholder="请输入密码"
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              aria-invalid={Boolean(fieldErrors.password)}
              disabled={submitting}
            />
            {fieldErrors.password ? (
              <p className="text-xs text-destructive">{fieldErrors.password}</p>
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
            {submitting ? '登录中…' : '登录'}
          </Button>
        </form>

        <p className="mt-4 text-center text-sm text-muted-foreground">
          还没有账号？{' '}
          <Link to="/register" className="font-medium text-primary hover:underline">
            注册
          </Link>
        </p>

        {IS_MOCK_ENABLED ? (
          <p className="mt-4 rounded-md bg-muted px-3 py-2 text-center text-xs text-muted-foreground">
            Mock 模式：预置账号 {MOCK_DEMO_ACCOUNT.username} / {MOCK_DEMO_ACCOUNT.password}，也可直接注册新账号
          </p>
        ) : null}
      </CardContent>
    </Card>
  )
}
