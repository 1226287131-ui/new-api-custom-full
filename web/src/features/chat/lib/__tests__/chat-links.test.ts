/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as published by
the Free Software Foundation, either version 3 of the License, or
(at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.
*/
import { describe, expect, test } from 'vitest'

import {
  chatLinkRequiresAgentConfig,
  parseChatConfig,
  resolveChatUrl,
} from '../chat-links'

describe('chat preset link classification', () => {
  test('keeps a templated HTTP link embedded in the web preset route', () => {
    const [preset] = parseChatConfig([
      {
        'KKAI 智能工作台':
          'https://chat.example/#baseUrl=https%3A%2F%2Fapi.example&apiKey={key}',
      },
    ])

    expect(preset.type).toBe('web')
  })

  test('keeps a plain HTTP link as an internal web preset', () => {
    const [preset] = parseChatConfig([{ 站内聊天: 'https://chat.example/' }])

    expect(preset.type).toBe('web')
  })

  test('recognizes the agent catalog placeholder', () => {
    const url = 'https://chat.example/#agentConfig={agentConfig}&apiKey={key}'

    expect(chatLinkRequiresAgentConfig(url)).toBe(true)
    expect(parseChatConfig([{ 工作台: url }])[0].type).toBe('web')
  })

  test('keeps native application links external', () => {
    const [preset] = parseChatConfig([
      { 'Cherry Studio': 'cherrystudio://providers?data={cherryConfig}' },
    ])

    expect(preset.type).toBe('custom-protocol')
  })

  test('encodes a linked agent catalog as a URL-safe UTF-8 fragment', () => {
    const url = resolveChatUrl({
      template: 'https://chat.example/#agentConfig={agentConfig}&apiKey={key}',
      apiKey: 'abc123',
      serverAddress: 'https://api.example.com',
      agentConfig: {
        baseUrl: 'https://api.example.com',
        defaultGroup: 'default',
        groups: [{ label: '中文分组', value: 'default', ratio: 1 }],
        modelsByGroup: { default: ['gpt-4o'] },
      },
    })

    expect(url).toContain('agentConfig=')
    expect(url).toContain('apiKey=sk-abc123')
    expect(url).not.toContain('{agentConfig}')
    expect(url).not.toContain('中文分组')
  })
})
