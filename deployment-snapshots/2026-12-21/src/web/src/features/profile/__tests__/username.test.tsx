/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AxiosError } from 'axios'
import { toast } from 'sonner'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { createAppQueryClient } from '@/lib/query-client'
import { STATUS_QUERY_KEY } from '@/lib/status-query'
import { useAuthStore } from '@/stores/auth-store'

import { Profile } from '..'

const account = {
  id: 42,
  username: 'sms_42',
  display_name: 'Alice',
  role: 1,
  permissions: { sidebar_settings: false },
}

afterEach(() => {
  useAuthStore.getState().auth.setUser(null)
  vi.restoreAllMocks()
})

async function openEditor(displayName = account.display_name) {
  const user = { ...account, display_name: displayName }
  useAuthStore.getState().auth.setUser(user)
  const client = createAppQueryClient()
  client.setQueryData(STATUS_QUERY_KEY, { quota_remind_enabled: false })
  const get = vi
    .spyOn(api, 'get')
    .mockResolvedValue({ data: { success: true, data: user } })
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true } })
  const success = vi.spyOn(toast, 'success')
  const keyboard = userEvent.setup()
  render(
    <QueryClientProvider client={client}>
      <Profile />
    </QueryClientProvider>
  )
  await screen.findByText('@sms_42')
  await keyboard.click(screen.getByRole('button', { name: 'Change Username' }))
  return {
    get,
    put,
    success,
    keyboard,
    input: screen.getByRole('textbox', { name: 'Username' }),
    save: screen.getByRole('button', { name: 'Save' }),
    cancel: screen.getByRole('button', { name: 'Cancel' }),
  }
}

it('disables unchanged and invalid names and discards the draft on cancel', async () => {
  const { input, save, cancel, keyboard, put } = await openEditor()
  expect(input).toHaveValue('sms_42')
  expect(save).toBeDisabled()
  expect(input).toHaveAttribute('maxlength', '20')
  for (const value of ['', 'ab', '4name', 'a-b', 'a'.repeat(21)]) {
    fireEvent.change(input, { target: { value } })
    await waitFor(() => expect(input).toBeInvalid())
    expect(save).toBeDisabled()
  }
  fireEvent.change(input, { target: { value: 'a'.repeat(20) } })
  await waitFor(() => expect(save).toBeEnabled())
  await keyboard.click(cancel)
  await keyboard.click(screen.getByRole('button', { name: 'Change Username' }))
  expect(screen.getByRole('textbox', { name: 'Username' })).toHaveValue(
    'sms_42'
  )
  expect(put).not.toHaveBeenCalled()
})

it('sends only the trimmed name on Enter, refreshes the profile and keeps a custom display name', async () => {
  const { get, put, success, keyboard, input } = await openEditor()
  get.mockResolvedValue({
    data: { success: true, data: { ...account, username: 'Ada_7' } },
  })
  await keyboard.clear(input)
  await keyboard.type(input, ' Ada_7 {Enter}')
  await screen.findByRole('button', { name: 'Change Username' })
  expect(put).toHaveBeenCalledExactlyOnceWith(
    '/api/user/self',
    { username: 'Ada_7' },
    { acceptAuthRotation: false }
  )
  expect(get).toHaveBeenCalledTimes(2)
  expect(screen.getByText('@Ada_7')).toBeVisible()
  expect(screen.getByRole('heading', { name: 'Alice' })).toBeVisible()
  expect(useAuthStore.getState().auth.user).toEqual({
    ...account,
    username: 'Ada_7',
  })
  expect(success).toHaveBeenCalledWith('Username changed successfully')
})

it('locks the editor during a save and updates a default SMS name even when the refresh fails', async () => {
  const { get, put, keyboard, input, save, cancel } = await openEditor('sms_42')
  get.mockRejectedValue(new Error('offline'))
  let completeSave!: () => void
  put.mockImplementation(
    () =>
      new Promise((resolve) => {
        completeSave = () => resolve({ data: { success: true } })
      })
  )
  fireEvent.change(input, { target: { value: 'Bob' } })
  await waitFor(() => expect(save).toBeEnabled())
  await keyboard.click(save)
  await waitFor(() => expect(input).toBeDisabled())
  expect(save).toBeDisabled()
  expect(cancel).toBeDisabled()
  completeSave()
  await screen.findByRole('button', { name: 'Change Username' })
  expect(screen.getByRole('heading', { name: 'Bob' })).toBeVisible()
  expect(screen.getByText('@Bob')).toBeVisible()
  expect(useAuthStore.getState().auth.user).toMatchObject({
    username: 'Bob',
    display_name: 'Bob',
  })
})

it('removes the editor if the active account changes', async () => {
  const { put } = await openEditor()
  act(() => {
    useAuthStore.getState().auth.setUser({ ...account, id: 43 })
  })
  expect(screen.queryByRole('textbox', { name: 'Username' })).toBeNull()
  expect(screen.queryByRole('button', { name: 'Change Username' })).toBeNull()
  expect(put).not.toHaveBeenCalled()
})

it.each(['business', 'conflict', 'network'])(
  'keeps the draft and the previous account details on a %s failure',
  async (failure) => {
    const { get, put, success, keyboard, input, save } = await openEditor()
    const data = { success: false, message: 'Username is already taken' }
    if (failure === 'business') {
      put.mockResolvedValue({ data })
    } else if (failure === 'network') {
      put.mockRejectedValue(new AxiosError('Network Error'))
    } else {
      put.mockRejectedValue({ response: { status: 409, data } })
    }
    fireEvent.change(input, { target: { value: 'Taken' } })
    await waitFor(() => expect(save).toBeEnabled())
    await keyboard.click(save)
    expect(await screen.findByRole('alert')).toHaveTextContent(
      failure === 'network' ? 'Failed to update profile' : data.message
    )
    expect(input).toBeInvalid()
    expect(input).toHaveValue('Taken')
    expect(input).toBeEnabled()
    expect(screen.getByText('@sms_42')).toBeVisible()
    expect(useAuthStore.getState().auth.user).toEqual(account)
    expect(get).toHaveBeenCalledTimes(1)
    expect(success).not.toHaveBeenCalled()
    fireEvent.change(input, { target: { value: 'New_name' } })
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull())
    expect(save).toBeEnabled()
  }
)
