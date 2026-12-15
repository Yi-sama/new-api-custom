import { Link } from '@tanstack/react-router'
import { useEffect, useId, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { PasswordInput } from '@/components/password-input'
import { Turnstile } from '@/components/turnstile'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupInput,
} from '@/components/ui/input-group'
import { api, isAuthBundle } from '@/lib/api'

import { useAuthRedirect } from '../hooks/use-auth-redirect'
import { useTurnstile } from '../hooks/use-turnstile'
import { getAffiliateCode } from '../lib/storage'

export function SMSAuthForm({
  mode = 'register',
}: {
  mode?: 'register' | 'reset'
}) {
  const { t } = useTranslation()
  const id = useId()
  const [phone, setPhone] = useState('')
  const [code, setCode] = useState('')
  const [password, setPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [challenge, setChallenge] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [widgetKey, setWidgetKey] = useState(0)
  const [agreed, setAgreed] = useState(false)
  const [resetDone, setResetDone] = useState(false)
  const [resendAt, setResendAt] = useState(0)
  const [secondsLeft, setSecondsLeft] = useState(0)
  const resetting = mode === 'reset'
  const { handleLoginSuccess } = useAuthRedirect()
  const turnstile = useTurnstile()
  const validPhone = /^1[3-9]\d{9}$/.test(phone)
  const PhoneInput = resetting ? InputGroupInput : Input
  const CodeInput = resetting ? InputGroupInput : Input
  const NewPasswordInput = resetting ? PasswordInput : Input
  const PhoneRow = resetting ? InputGroup : 'div'
  const CodeRow = resetting ? InputGroup : 'div'

  useEffect(() => {
    if (!resendAt) return
    const timer = window.setInterval(() => {
      const remaining = Math.max(0, Math.ceil((resendAt - Date.now()) / 1000))
      setSecondsLeft(remaining)
      if (!remaining) window.clearInterval(timer)
    }, 250)
    return () => window.clearInterval(timer)
  }, [resendAt])
  const passwordValid =
    password.trim() !== '' &&
    [...password].length >= 8 &&
    [...password].length <= 20
  const passwordMismatch =
    resetting && confirmPassword !== '' && confirmPassword !== password
  const canSubmit =
    validPhone &&
    Boolean(challenge) &&
    /^\d{6}$/.test(code) &&
    !busy &&
    passwordValid &&
    (resetting ? password === confirmPassword : agreed)

  async function send() {
    if (!turnstile.validateTurnstile()) return
    setError('')
    setBusy(true)
    try {
      const { data } = await api.post(
        '/api/user/sms/send',
        { mode, phone },
        {
          params: { turnstile: turnstile.turnstileToken },
          skipAuthRefresh: true,
        }
      )
      if (!data?.success || typeof data.data?.challenge !== 'string') {
        setError(t('Could not send a verification code'))
        return
      }
      setChallenge(data.data.challenge)
      if (resetting) {
        setCode('')
        setSecondsLeft(60)
        setResendAt(Date.now() + 60_000)
      }
    } catch {
      setError(t('Could not send a verification code'))
    } finally {
      setBusy(false)
      turnstile.setTurnstileToken('')
      setWidgetKey((key) => key + 1)
    }
  }

  async function verify() {
    setError('')
    setBusy(true)
    try {
      const { data } = await api.post(
        '/api/user/sms/verify',
        {
          mode,
          phone,
          challenge,
          code,
          password,
          ...(resetting ? {} : { invite: getAffiliateCode() ?? '' }),
        },
        { skipAuthRefresh: true }
      )
      if (resetting && data?.success === true) {
        setPassword('')
        setConfirmPassword('')
        setCode('')
        setChallenge('')
        setResetDone(true)
        return
      }
      if (!data?.success || !isAuthBundle(data.data)) {
        setError(t('Phone verification failed'))
        return
      }
      await handleLoginSuccess(data.data)
    } catch {
      setError(
        t(resetting ? 'Could not reset password' : 'Phone verification failed')
      )
    } finally {
      setBusy(false)
    }
  }

  if (resetDone) {
    return (
      <div className='space-y-3'>
        <p role='status'>{t('Password reset successfully')}</p>
        <Link to='/sign-in' className='text-primary underline'>
          {t('Sign in')}
        </Link>
      </div>
    )
  }

  return (
    <form
      className='space-y-3'
      onSubmit={(event) => {
        event.preventDefault()
        if (canSubmit) {
          void verify()
        }
      }}
    >
      <div className='space-y-1'>
        <label className='text-sm font-medium' htmlFor={`${id}-phone`}>
          {t('Mainland China mobile number')}
        </label>
        <PhoneRow
          className={resetting ? 'h-10' : 'flex min-w-0 items-center gap-2'}
        >
          {resetting ? (
            <InputGroupAddon className='shrink-0 px-3'>
              <span className='border-border border-e pe-3'>+86</span>
            </InputGroupAddon>
          ) : (
            <span className='text-muted-foreground shrink-0 text-sm'>+86</span>
          )}
          <PhoneInput
            id={`${id}-phone`}
            type='tel'
            autoComplete='tel-national'
            inputMode='numeric'
            value={phone}
            disabled={busy}
            onChange={(event) => {
              setPhone(event.target.value)
              setChallenge('')
              setCode('')
            }}
          />
          {!resetting && (
            <Button
              type='button'
              variant='outline'
              disabled={!validPhone || busy}
              onClick={() => void send()}
            >
              {t(challenge ? 'Resend code' : 'Send code')}
            </Button>
          )}
        </PhoneRow>
      </div>
      {turnstile.isTurnstileEnabled && (
        <Turnstile
          key={widgetKey}
          siteKey={turnstile.turnstileSiteKey}
          onVerify={turnstile.setTurnstileToken}
          onExpire={() => turnstile.setTurnstileToken('')}
        />
      )}
      {(resetting || challenge) && (
        <div className='space-y-1'>
          <label className='text-sm font-medium' htmlFor={`${id}-code`}>
            {resetting ? t('6-digit SMS code') : t('Verification Code')}
          </label>
          <CodeRow className={resetting ? 'h-10' : undefined}>
            <CodeInput
              id={`${id}-code`}
              autoComplete='one-time-code'
              inputMode='numeric'
              maxLength={6}
              value={code}
              disabled={busy}
              onChange={(event) =>
                setCode(event.target.value.replaceAll(/\D/g, ''))
              }
            />
            {resetting && (
              <InputGroupAddon align='inline-end' className='shrink-0'>
                <InputGroupButton
                  className='border-border text-primary h-7 w-32 justify-center rounded-none border-s whitespace-nowrap'
                  disabled={!validPhone || busy || secondsLeft > 0}
                  onClick={() => void send()}
                >
                  {secondsLeft > 0
                    ? t('Resend ({{seconds}}s)', { seconds: secondsLeft })
                    : t(challenge ? 'Resend code' : 'Send code')}
                </InputGroupButton>
              </InputGroupAddon>
            )}
          </CodeRow>
        </div>
      )}
      <div className='space-y-1'>
        <label className='text-sm font-medium' htmlFor={`${id}-password`}>
          {resetting ? t('New Password') : t('Password')}
        </label>
        <NewPasswordInput
          id={`${id}-password`}
          className={resetting ? '[&>input]:h-10 [&>input]:pe-10' : undefined}
          {...(resetting ? {} : { type: 'password' })}
          autoComplete='new-password'
          value={password}
          disabled={busy}
          onChange={(event) => setPassword(event.target.value)}
        />
        {!resetting && (
          <p className='text-muted-foreground text-sm'>
            {t(
              'Use 8 to 20 characters. Sign in later with your mobile number and password.'
            )}
          </p>
        )}
      </div>
      {resetting && (
        <div className='space-y-1'>
          <label className='text-sm font-medium' htmlFor={`${id}-confirm`}>
            {t('Confirm New Password')}
          </label>
          <PasswordInput
            id={`${id}-confirm`}
            className='[&>input]:h-10 [&>input]:pe-10'
            autoComplete='new-password'
            value={confirmPassword}
            disabled={busy}
            aria-invalid={passwordMismatch}
            aria-describedby={passwordMismatch ? `${id}-mismatch` : undefined}
            onChange={(event) => setConfirmPassword(event.target.value)}
          />
          {passwordMismatch && (
            <p id={`${id}-mismatch`} className='text-destructive text-sm'>
              {t('Passwords do not match')}
            </p>
          )}
        </div>
      )}
      {!resetting && (
        <label className='flex items-center gap-2 text-sm'>
          <input
            type='checkbox'
            checked={agreed}
            onChange={(event) => setAgreed(event.target.checked)}
          />
          {t('I agree to the terms and privacy policy')}
        </label>
      )}
      {error && (
        <p role='alert' className='text-destructive text-sm'>
          {error}
        </p>
      )}
      <Button type='submit' className='w-full' disabled={!canSubmit}>
        {resetting ? t('Reset password') : t('Sign up')}
      </Button>
    </form>
  )
}
