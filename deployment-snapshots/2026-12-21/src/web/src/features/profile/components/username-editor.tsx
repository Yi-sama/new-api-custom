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
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { Check, Pencil, X } from 'lucide-react'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import {
  createServerError,
  getServerErrorMessage,
} from '@/lib/server-error-message'

import { updateUserProfile } from '../api'
import { usernameSchema, type UsernameForm } from '../lib/username'

interface UsernameEditorProps {
  username: string
  onUsernameChanged: (username: string) => Promise<void>
}

export function UsernameEditor(props: UsernameEditorProps) {
  const { t } = useTranslation()
  const [editing, setEditing] = useState(false)
  const form = useForm<UsernameForm>({
    resolver: zodResolver(usernameSchema),
    mode: 'onChange',
    defaultValues: { username: props.username },
  })
  const save = useMutation({
    mutationFn: async (username: string) => {
      const response = await updateUserProfile({ username })
      if (!response.success) {
        throw createServerError(response, t('Failed to update profile'))
      }
    },
    onSuccess: async (_, username) => {
      await props.onUsernameChanged(username)
      setEditing(false)
      toast.success(t('Username changed successfully'))
    },
    onError: (error) => {
      const fallback = t('Failed to update profile')
      form.setError('username', {
        type: 'server',
        message:
          isAxiosError(error) && !error.response
            ? fallback
            : getServerErrorMessage(error, fallback),
      })
    },
  })

  if (!editing) {
    return (
      <Button
        type='button'
        variant='ghost'
        size='sm'
        onClick={() => {
          form.reset({ username: props.username })
          setEditing(true)
        }}
      >
        <Pencil data-icon='inline-start' aria-hidden='true' />
        {t('Change Username')}
      </Button>
    )
  }

  function onSubmit(data: UsernameForm): void {
    if (save.isPending || data.username === props.username) return
    save.mutate(data.username)
  }

  return (
    <Form {...form}>
      <form onSubmit={form.handleSubmit(onSubmit)} className='w-full max-w-md'>
        <FormField
          control={form.control}
          name='username'
          render={({ field, fieldState }) => (
            <FormItem>
              <FormLabel>{t('Username')}</FormLabel>
              <div className='flex items-center gap-2'>
                <FormControl>
                  <Input
                    {...field}
                    autoComplete='username'
                    maxLength={20}
                    disabled={save.isPending}
                    className='flex-1'
                  />
                </FormControl>
                <Button
                  type='submit'
                  size='icon'
                  aria-label={t('Save')}
                  title={t('Save')}
                  disabled={
                    save.isPending ||
                    (fieldState.invalid &&
                      fieldState.error?.type !== 'server') ||
                    field.value.trim() === props.username
                  }
                >
                  {save.isPending ? (
                    <Spinner aria-label={t('Loading')} />
                  ) : (
                    <Check aria-hidden='true' />
                  )}
                </Button>
                <Button
                  type='button'
                  size='icon'
                  variant='ghost'
                  aria-label={t('Cancel')}
                  title={t('Cancel')}
                  disabled={save.isPending}
                  onClick={() => setEditing(false)}
                >
                  <X aria-hidden='true' />
                </Button>
              </div>
              <FormDescription className='text-xs'>
                {t(
                  'Username must be 3 to 20 letters, digits or underscores and start with a letter'
                )}
              </FormDescription>
              {fieldState.error?.type === 'server' && (
                <FormMessage role='alert' className='text-xs' />
              )}
            </FormItem>
          )}
        />
      </form>
    </Form>
  )
}
