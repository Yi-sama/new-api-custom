import { createInstance } from 'i18next'
import { expect, it } from 'vitest'
import zhCN from '../locales/zh.json'

it('renders the SMS registration instructions in Simplified Chinese', async () => {
  const i18n = createInstance()
  await i18n.init({ lng: 'zhCN', resources: { zhCN } })

  expect(
    [
      'Mainland China mobile number',
      'Use 8 to 20 characters. Sign in later with your mobile number and password.',
      'I agree to the terms and privacy policy',
      'Could not send a verification code',
      'Phone verification failed',
    ].map((key) => i18n.t(key))
  ).toEqual([
    '中国大陆手机号',
    '密码须为 8 至 20 个字符。注册后可使用手机号和密码登录。',
    '我同意服务条款和隐私政策',
    '无法发送验证码',
    '手机号验证失败',
  ])
})

it('localizes the account field and password visibility controls in Simplified Chinese', async () => {
  const i18n = createInstance()
  await i18n.init({ lng: 'zhCN', resources: { zhCN } })

  expect(i18n.t('Username, email, or mobile number')).toBe(
    '用户名、邮箱或手机号'
  )
  expect(i18n.t('Show password')).toBe('显示密码')
  expect(i18n.t('Hide password')).toBe('隐藏密码')
})
