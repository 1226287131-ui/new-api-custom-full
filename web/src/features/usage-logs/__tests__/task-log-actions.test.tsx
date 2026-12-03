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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  flexRender,
  getCoreRowModel,
  useReactTable,
} from '@tanstack/react-table'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { useSystemConfigStore } from '@/stores/system-config-store'

import { useTaskLogsColumns } from '../components/columns/task-logs-columns'
import { UsageLogsMobileList } from '../components/usage-logs-mobile-card'
import { UsageLogsProvider } from '../components/usage-logs-provider'
import type { TaskLog } from '../types'

const task: TaskLog = {
  id: 1,
  user_id: 7,
  platform: 'openai-video',
  task_id: 'task_owned_video',
  model_name: 'video-model',
  action: 'TEXT_GENERATE',
  channel_id: 0,
  group: 'default',
  quota: 100,
  submit_time: 1,
  status: 'SUCCESS',
  legacy_video_available: true,
  video_available: true,
  result_url: '/video-cache/task_owned_video.mp4',
  request_body: {
    model: 'video-model',
    prompt: 'An ocean at sunrise',
    seconds: 14,
  },
  request_body_complete: true,
}

function TaskActionsTable(props: {
  log: TaskLog
  isAdmin?: boolean
  mobile?: boolean
}) {
  const columns = useTaskLogsColumns(props.isAdmin ?? false, false)
  const table = useReactTable({
    columns,
    data: [props.log],
    getCoreRowModel: getCoreRowModel(),
  })
  if (props.mobile) {
    return <UsageLogsMobileList table={table} logCategory='task' />
  }
  return (
    <table>
      <thead>
        {table.getHeaderGroups().map((group) => (
          <tr key={group.id}>
            {group.headers.map((header) => (
              <th key={header.id}>
                {flexRender(
                  header.column.columnDef.header,
                  header.getContext()
                )}
              </th>
            ))}
          </tr>
        ))}
      </thead>
      <tbody>
        {table.getRowModel().rows.map((row) => (
          <tr key={row.id}>
            {row.getVisibleCells().map((cell) => (
              <td key={cell.id}>
                {flexRender(cell.column.columnDef.cell, cell.getContext())}
              </td>
            ))}
          </tr>
        ))}
      </tbody>
    </table>
  )
}

let queryClient: QueryClient
const originalGetAnimations = Object.getOwnPropertyDescriptor(
  Element.prototype,
  'getAnimations'
)

beforeEach(() => {
  useSystemConfigStore.setState(useSystemConfigStore.getInitialState(), true)
  Object.defineProperty(Element.prototype, 'getAnimations', {
    configurable: true,
    value: vi.fn(() => []),
  })
  queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  })
})

afterEach(() => {
  useSystemConfigStore.setState(useSystemConfigStore.getInitialState(), true)
  queryClient.clear()
  if (originalGetAnimations) {
    Object.defineProperty(
      Element.prototype,
      'getAnimations',
      originalGetAnimations
    )
  } else {
    Reflect.deleteProperty(Element.prototype, 'getAnimations')
  }
})

function renderTask(log: TaskLog = task, isAdmin = false, mobile = false) {
  return render(
    <QueryClientProvider client={queryClient}>
      <UsageLogsProvider>
        <TaskActionsTable log={log} isAdmin={isAdmin} mobile={mobile} />
      </UsageLogsProvider>
    </QueryClientProvider>
  )
}

describe('task log actions', () => {
  it.each([false, true])(
    'shows the settled task cost after details (admin=%s)',
    (isAdmin) => {
      renderTask({ ...task, quota: 12500 }, isAdmin)
      const headers = screen.getAllByRole('columnheader')
      const index = headers.findIndex((header) => header.textContent === 'Cost')
      expect(index).toBeGreaterThan(0)
      expect(headers[index - 1]).toHaveTextContent(/^Details$/)
      expect(screen.getAllByRole('row')[1].children[index]).toHaveTextContent(
        '$0.025'
      )
      expect(screen.queryByText('Pre-consumed')).not.toBeInTheDocument()
    }
  )

  it.each(['NOT_START', 'SUBMITTED', 'QUEUED', 'IN_PROGRESS'])(
    'labels the cost as pre-consumed while the task is %s',
    (status) => {
      renderTask({ ...task, status, quota: 5000 })
      expect(screen.getByText('$0.01')).toBeVisible()
      expect(screen.getByText('Pre-consumed')).toBeVisible()
    }
  )

  it.each([
    { quota: 0, amount: '$0' },
    { quota: 5000, amount: '$0.01' },
    { quota: 1, amount: '$0.000002' },
  ])(
    'shows the recorded remaining charge $quota for failed tasks',
    ({ quota, amount }) => {
      renderTask({ ...task, status: 'FAILURE', quota })
      expect(screen.getByText(amount)).toBeVisible()
      expect(screen.queryByText('Pre-consumed')).not.toBeInTheDocument()
    }
  )

  it('shows a placeholder when a historical task has no cost', () => {
    const { quota: _quota, ...historical } = task
    renderTask(historical as TaskLog)
    const headers = screen.getAllByRole('columnheader')
    const index = headers.findIndex((header) => header.textContent === 'Cost')
    expect(index).toBeGreaterThanOrEqual(0)
    expect(screen.getAllByRole('row')[1].children[index]).toHaveTextContent('-')
    expect(screen.queryByText('$0')).not.toBeInTheDocument()
  })

  it('updates the visible cost from pre-consumed to settled on task refresh', () => {
    const rendered = renderTask({ ...task, status: 'IN_PROGRESS', quota: 5000 })
    expect(screen.getByText('Pre-consumed')).toBeVisible()
    rendered.rerender(
      <QueryClientProvider client={queryClient}>
        <UsageLogsProvider>
          <TaskActionsTable log={{ ...task, quota: 12500 }} />
        </UsageLogsProvider>
      </QueryClientProvider>
    )
    expect(screen.getByText('$0.025')).toBeVisible()
    expect(screen.queryByText('Pre-consumed')).not.toBeInTheDocument()
  })

  it('shows task cost and pre-consumed status in the mobile summary', () => {
    renderTask({ ...task, status: 'IN_PROGRESS', quota: 5000 }, false, true)
    expect(screen.getByText('Cost')).toBeVisible()
    expect(screen.getByText('$0.01')).toBeVisible()
    expect(screen.getByText('Pre-consumed')).toBeVisible()
  })

  it.each([false, true])('shows the task model (admin=%s)', (isAdmin) => {
    renderTask(task, isAdmin)
    expect(
      screen.getByRole('columnheader', { name: 'Model' })
    ).toBeInTheDocument()
    expect(screen.getByTitle('video-model')).toHaveTextContent('video-model')
  })

  it('shows a placeholder when the task model is unavailable', () => {
    renderTask({ ...task, model_name: '' })
    const headers = screen.getAllByRole('columnheader')
    const index = headers.findIndex((header) => header.textContent === 'Model')
    expect(index).toBeGreaterThanOrEqual(0)
    expect(screen.getAllByRole('row')[1].children[index]).toHaveTextContent('-')
  })

  it('shows the task model in the mobile summary', () => {
    renderTask(task, false, true)
    expect(screen.getByText('Model')).toBeVisible()
    expect(screen.getByTitle('video-model')).toHaveTextContent('video-model')
  })
  it('places the admin plugin column last, after task cost', () => {
    renderTask(task, true)
    const headers = screen.getAllByRole('columnheader')
    expect(headers.at(-2)).toHaveTextContent(/^Cost$/)
    expect(headers.at(-1)).toHaveTextContent(/^Plugin$/)
  })

  it('keeps plugin information hidden from ordinary users', () => {
    renderTask()
    expect(
      screen.queryByRole('columnheader', { name: 'Plugin' })
    ).not.toBeInTheDocument()
    expect(screen.getAllByRole('columnheader').at(-1)).toHaveTextContent(
      /^Cost$/
    )
  })

  it.each([false, true])(
    'opens the stored request body for an authorized task (admin=%s)',
    async (isAdmin) => {
      renderTask(task, isAdmin)
      await userEvent.click(
        screen.getByRole('button', { name: 'View request' })
      )
      const dialog = await screen.findByRole('dialog', { name: 'Request Body' })
      expect(dialog).toHaveTextContent('An ocean at sunrise')
      expect(dialog).toHaveTextContent('"seconds": 14')
      expect(within(dialog).getByTitle('Copy to clipboard')).toBeEnabled()
    }
  )

  it('opens the local cached mp4 from the single video preview entry', async () => {
    renderTask()
    const previewButtons = screen.getAllByRole('button', {
      name: 'Click to preview video',
    })
    expect(previewButtons).toHaveLength(1)
    expect(
      screen.queryByRole('button', { name: 'View video' })
    ).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'View details' })).toBeEnabled()

    await userEvent.click(previewButtons[0])
    expect(await screen.findByLabelText('Generated video')).toHaveAttribute(
      'src',
      '/video-cache/task_owned_video.mp4'
    )
  })

  it('uses the local cached mp4 for plugin-backed video tasks', async () => {
    renderTask({
      ...task,
      legacy_video_available: false,
      video_available: true,
      admin_info: {
        task_plugin: {
          key: 'video-plugin',
          name: 'Video plugin',
        },
      },
    })

    await userEvent.click(
      screen.getByRole('button', { name: 'Click to preview video' })
    )
    expect(await screen.findByLabelText('Generated video')).toHaveAttribute(
      'src',
      '/video-cache/task_owned_video.mp4'
    )
  })

  it('does not offer an empty request body for historical tasks', () => {
    renderTask({ ...task, request_body: undefined })
    expect(
      screen.queryByRole('button', { name: 'View request' })
    ).not.toBeInTheDocument()
  })

  it('warns users when only a normalized request was recorded', async () => {
    renderTask({ ...task, request_body_complete: false })
    await userEvent.click(screen.getByRole('button', { name: 'View request' }))
    expect(
      await screen.findByRole('dialog', { name: 'Request Body' })
    ).toHaveTextContent(
      'The original request body exceeded the storage limit, so a normalized request was recorded instead.'
    )
  })

  it('still opens failure details without showing a video action', async () => {
    renderTask({
      ...task,
      status: 'FAILURE',
      result_url: '',
      legacy_video_available: false,
      fail_reason: 'Generation failed',
    })
    await userEvent.click(screen.getByRole('button', { name: 'View details' }))
    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent('Generation failed')
    expect(
      screen.queryByRole('button', { name: 'Click to preview video' })
    ).not.toBeInTheDocument()
  })
})
