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
import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import { act, cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { toast } from 'sonner'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { createAppQueryClient } from '@/lib/query-client'

import { groupMarkupSchema } from '../../lib/group-markup'
import { UserGroupMarkupDialog } from '../user-group-markup-dialog'

const clients: QueryClient[] = []

function renderMarkup(onOpenChange = vi.fn()) {
  const client = createAppQueryClient()
  client.setDefaultOptions({ queries: { retry: false } })
  clients.push(client)
  render(
    <QueryClientProvider client={client}>
      <UserGroupMarkupDialog
        user={{ id: 42, username: 'reseller' }}
        onOpenChange={onOpenChange}
      />
    </QueryClientProvider>
  )
  return onOpenChange
}

beforeEach(() => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { percent: 20 } },
  })
  vi.spyOn(api, 'put').mockImplementation(async (_url, data) => ({
    data: { success: true, data },
  }))
  vi.spyOn(toast, 'success').mockImplementation(() => 'success')
  vi.spyOn(toast, 'error').mockImplementation(() => 'error')
})

afterEach(async () => {
  cleanup()
  clients.splice(0).forEach((client) => client.clear())
  vi.restoreAllMocks()
  await i18next.changeLanguage('en')
})

it('disables saving until the saved percentage has loaded', () => {
  vi.mocked(api.get).mockReturnValue(new Promise(() => undefined))
  renderMarkup()
  expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
  expect(screen.queryByLabelText('Group markup (%)')).not.toBeInTheDocument()
})

it.each([20, 0])(
  'saves %s as an absolute percentage and closes after success',
  async (percent) => {
    const onOpenChange = renderMarkup()
    const input = await screen.findByLabelText('Group markup (%)')
    expect(input).toHaveValue('20')
    await userEvent.clear(input)
    await userEvent.type(input, String(percent))
    expect(
      screen.getByText(
        `Effective ratio = existing ratio × ${1 + percent / 100}`
      )
    ).toBeVisible()
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(api.put).toHaveBeenCalledWith('/api/user/42/group-markup', {
        percent,
      })
    )
    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false))
  }
)

it('rejects excessive precision with a field error and keeps saving disabled', async () => {
  renderMarkup()
  const input = await screen.findByLabelText('Group markup (%)')
  await userEvent.clear(input)
  await userEvent.type(input, '20.001')
  await waitFor(() => expect(input).toHaveAttribute('aria-invalid', 'true'))
  expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
  expect(api.put).not.toHaveBeenCalled()
})

it('keeps the form open with the entered value when saving fails', async () => {
  vi.mocked(api.put).mockResolvedValue({
    data: { success: false, message: 'Configuration could not be saved' },
  })
  const onOpenChange = renderMarkup()
  const input = await screen.findByLabelText('Group markup (%)')
  await userEvent.clear(input)
  await userEvent.type(input, '12.34')
  await userEvent.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(toast.error).toHaveBeenCalledWith('Configuration could not be saved')
  )
  expect(onOpenChange).not.toHaveBeenCalled()
  expect(input).toHaveValue('12.34')
  expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
})

it('shows a retry after a configuration read fails and loads the saved value on retry', async () => {
  vi.mocked(api.get).mockResolvedValueOnce({
    data: { success: false, message: 'Configuration is unavailable' },
  })
  renderMarkup()
  const retry = await screen.findByRole('button', { name: 'Retry' })
  expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
  await userEvent.click(retry)
  expect(await screen.findByLabelText('Group markup (%)')).toHaveValue('20')
  expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
})

it('locks editing and dismissal while saving and closes when the response succeeds', async () => {
  let finishSave!: (value: {
    data: { success: boolean; data: { percent: number } }
  }) => void
  vi.mocked(api.put).mockReturnValue(
    new Promise((resolve) => {
      finishSave = resolve
    })
  )
  const onOpenChange = renderMarkup()
  const input = await screen.findByLabelText('Group markup (%)')
  await userEvent.click(screen.getByRole('button', { name: 'Save' }))
  expect(
    await screen.findByRole('button', { name: 'Saving...' })
  ).toBeDisabled()
  expect(input).toBeDisabled()
  expect(screen.getByRole('button', { name: 'Cancel' })).toBeDisabled()
  await userEvent.keyboard('{Escape}')
  expect(onOpenChange).not.toHaveBeenCalled()
  await act(async () =>
    finishSave({ data: { success: true, data: { percent: 20 } } })
  )
  await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false))
})

it('validates the allowed percentage range and decimal precision', () => {
  for (const percent of ['0', '20', '12.34', '1000', '0.01']) {
    expect(groupMarkupSchema.safeParse({ percent }).success).toBe(true)
  }
  for (const percent of ['', '-1', 'NaN', 'Infinity', '1000.01', '20.001']) {
    expect(groupMarkupSchema.safeParse({ percent }).success).toBe(false)
  }
})

it('updates the multiplier for all interface languages and falls back for unknown languages', async () => {
  renderMarkup()
  const input = await screen.findByLabelText('Group markup (%)')
  await userEvent.clear(input)
  await userEvent.type(input, '12.34')
  for (const [language, multiplier] of [
    ['zhCN', '1.1234'],
    ['zhTW', '1.1234'],
    ['en', '1.1234'],
    ['fr', '1,1234'],
    ['ru', '1,1234'],
    ['ja', '1.1234'],
    ['vi', '1,1234'],
    ['unknown-language', '1.1234'],
  ]) {
    await act(async () => {
      await i18next.changeLanguage(language)
    })
    expect(
      screen.getByText(`Effective ratio = existing ratio × ${multiplier}`)
    ).toBeVisible()
  }
})
