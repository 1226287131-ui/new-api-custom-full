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
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import type { FunctionComponent } from 'react'
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'
import { STATUS_QUERY_KEY } from '@/lib/status-query'
import { Route } from '@/routes/_authenticated/chat/$chatId'
import { useAuthStore } from '@/stores/auth-store'

import type { ChatAgentConfig } from '../chat-links'

const ChatPage = Route.options.component as FunctionComponent
const clients: QueryClient[] = []
const template = 'https://chat.example/#apiKey={key}&agentConfig={agentConfig}'

function renderChat(url = template) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  clients.push(client)
  client.setQueryData(STATUS_QUERY_KEY, {
    server_address: 'https://api.example',
    chats: [{ Workspace: url }],
  })
  const router = createRouter({
    routeTree: createRootRoute({ component: ChatPage }),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  return render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
}

async function respondToApiGet(url: string) {
  if (url === '/api/token/?p=1&size=50') {
    return { data: { success: true, data: { items: [{ id: 71, status: 1 }] } } }
  }
  if (url === '/api/user/self/groups') {
    return {
      data: {
        success: true,
        data: {
          对话分组: { desc: 'Chat', ratio: 1 },
          图片分组: { desc: 'Images', ratio: 0.8 },
        },
      },
    }
  }
  if (url === '/api/user/models') {
    return { data: { success: true, data: ['chat-model', 'image-model'] } }
  }
  throw new Error(`Unexpected endpoint ${url}`)
}

beforeEach(() => {
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  vi.spyOn(Route, 'useParams').mockReturnValue({ chatId: '0' })
  useAuthStore.getState().auth.setUser({
    id: 17,
    username: 'workspace-user',
    role: 1,
  })
  vi.spyOn(api, 'get').mockImplementation(respondToApiGet)
  vi.spyOn(api, 'post').mockImplementation(async (url) => {
    if (url === '/api/token/71/key') {
      return { data: { success: true, data: { key: 'test-key' } } }
    }
    throw new Error(`Unexpected endpoint ${url}`)
  })
})

afterEach(() => {
  cleanup()
  clients.splice(0).forEach((client) => client.clear())
  useAuthStore.setState(useAuthStore.getInitialState(), true)
})

describe('embedded workbench', () => {
  test('loads the current user key and group models into the iframe', async () => {
    renderChat()

    const frame = await screen.findByTitle('Chat preset: Workspace')
    const url = new URL(frame.getAttribute('src') || '')
    const params = new URLSearchParams(url.hash.slice(1))
    const encoded = params.get('agentConfig') || ''
    const config = JSON.parse(
      Buffer.from(encoded, 'base64url').toString('utf8')
    ) as ChatAgentConfig

    expect(params.get('apiKey')).toBe('sk-test-key')
    expect(config.baseUrl).toBe('https://api.example')
    expect(config.defaultGroup).toBe('对话分组')
    expect(config.groups.map((group) => group.value)).toEqual([
      '对话分组',
      '图片分组',
    ])
    expect(config.modelsByGroup).toEqual({
      对话分组: ['chat-model', 'image-model'],
      图片分组: ['chat-model', 'image-model'],
    })
    expect(api.get).toHaveBeenCalledWith('/api/user/models', {
      params: { group: '图片分组' },
    })
    expect(frame).toHaveAttribute('referrerpolicy', 'no-referrer')
  })

  test('shows the server failure when the group catalog cannot load', async () => {
    vi.mocked(api.get).mockImplementation(async (url) => {
      if (url === '/api/user/self/groups') {
        return { data: { success: false, message: 'Group access denied' } }
      }
      return respondToApiGet(url)
    })
    renderChat()

    expect(await screen.findByText('Group access denied')).toBeVisible()
    expect(
      screen.queryByTitle('Chat preset: Workspace')
    ).not.toBeInTheDocument()
  })

  test('shows an error when the current user has no available groups', async () => {
    vi.mocked(api.get).mockImplementation(async (url) => {
      if (url === '/api/user/self/groups') {
        return { data: { success: true, data: {} } }
      }
      return respondToApiGet(url)
    })
    renderChat()

    expect(
      await screen.findByText('No available groups found for this chat link.')
    ).toBeVisible()
    expect(
      screen.queryByTitle('Chat preset: Workspace')
    ).not.toBeInTheDocument()
  })

  test('keeps plain web embeds usable without fetching keys or groups', async () => {
    renderChat('https://chat.example/')

    expect(await screen.findByTitle('Chat preset: Workspace')).toHaveAttribute(
      'src',
      'https://chat.example/'
    )
    expect(api.get).not.toHaveBeenCalled()
    expect(api.post).not.toHaveBeenCalled()
  })

  test('waits for the catalog before creating the iframe', async () => {
    let resolveGroups!: (value: { data: unknown }) => void
    const groups = new Promise<{ data: unknown }>((resolve) => {
      resolveGroups = resolve
    })
    vi.mocked(api.get).mockImplementation(async (url) => {
      if (url === '/api/user/self/groups') return groups
      return respondToApiGet(url)
    })
    renderChat()

    await waitFor(() =>
      expect(api.get).toHaveBeenCalledWith('/api/user/self/groups')
    )
    expect(
      screen.queryByTitle('Chat preset: Workspace')
    ).not.toBeInTheDocument()
    resolveGroups({
      data: { success: true, data: { default: { desc: '', ratio: 1 } } },
    })
    expect(
      await screen.findByTitle('Chat preset: Workspace')
    ).toBeInTheDocument()
  })
})
