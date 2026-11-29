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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { toIntlLocale } from '@/i18n/languages'

import { getUserGroupMarkup, updateUserGroupMarkup } from '../api'
import {
  groupMarkupSchema,
  type GroupMarkupFormValues,
} from '../lib/group-markup'

interface UserGroupMarkupDialogProps {
  user: { id: number; username: string }
  onOpenChange: (open: boolean) => void
}

export function UserGroupMarkupDialog(props: UserGroupMarkupDialogProps) {
  const { t, i18n } = useTranslation()
  const queryClient = useQueryClient()
  const queryKey = ['user-group-markup', props.user.id]
  const query = useQuery({
    queryKey,
    queryFn: () => getUserGroupMarkup(props.user.id),
    gcTime: 0,
    refetchOnWindowFocus: false,
  })
  const form = useForm<GroupMarkupFormValues>({
    resolver: zodResolver(groupMarkupSchema),
    mode: 'onChange',
    values: { percent: query.data ? String(query.data.percent) : '' },
  })
  const mutation = useMutation({
    mutationFn: (percent: number) =>
      updateUserGroupMarkup(props.user.id, percent),
    onSuccess: (data) => {
      queryClient.setQueryData(queryKey, data)
      void queryClient.invalidateQueries({ queryKey: ['pricing'] })
      void queryClient.invalidateQueries({ queryKey: ['user-groups'] })
      toast.success(t('Group markup saved'))
      props.onOpenChange(false)
    },
  })
  const percent = form.watch('percent')
  const valid = groupMarkupSchema.safeParse({ percent }).success
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  // Two decimal percentage places require four decimal multiplier places.
  const multiplier = new Intl.NumberFormat(locale, {
    maximumFractionDigits: 4,
  }).format(1 + Number(percent) / 100)

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!mutation.isPending) props.onOpenChange(open)
      }}
      title={t('Set group markup')}
      description={t('Set group markup for {{username}}', {
        username: props.user.username,
      })}
      contentHeight='auto'
      footer={
        <>
          <Button
            variant='outline'
            disabled={mutation.isPending}
            onClick={() => props.onOpenChange(false)}
          >
            {t('Cancel')}
          </Button>
          <Button
            disabled={
              query.isPending || query.isError || !valid || mutation.isPending
            }
            onClick={form.handleSubmit((values) =>
              mutation.mutate(Number(values.percent))
            )}
          >
            {mutation.isPending ? t('Saving...') : t('Save')}
          </Button>
        </>
      }
    >
      {query.isPending && <LoadingState />}
      {query.isError && (
        <ErrorState
          title={t('Failed to load')}
          onRetry={() => void query.refetch()}
        />
      )}
      {query.data && !query.isError && (
        <Form {...form}>
          <form
            className='space-y-4'
            onSubmit={form.handleSubmit((values) =>
              mutation.mutate(Number(values.percent))
            )}
          >
            <p className='text-muted-foreground text-sm'>
              {t(
                'Applies to all current and future billing groups, including user-specific ratios. Set 0% to restore the existing ratios.'
              )}
            </p>
            <FormField
              control={form.control}
              name='percent'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Group markup (%)')}</FormLabel>
                  <FormControl>
                    <Input
                      {...field}
                      inputMode='decimal'
                      disabled={mutation.isPending}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            {valid && (
              <p className='text-sm'>
                {t('Effective ratio = existing ratio × {{multiplier}}', {
                  multiplier,
                })}
              </p>
            )}
            <p className='text-muted-foreground text-sm'>
              {t(
                'New requests use the saved markup. Submitted tasks keep their original billing ratio.'
              )}
            </p>
          </form>
        </Form>
      )}
    </Dialog>
  )
}
