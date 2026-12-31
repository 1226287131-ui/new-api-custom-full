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
import { useQuery } from '@tanstack/react-query'
import { Link, createFileRoute, redirect } from '@tanstack/react-router'
import { MessageCircleWarning } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { useActiveChatKey } from '@/features/chat/hooks/use-active-chat-key'
import { useChatPresets } from '@/features/chat/hooks/use-chat-presets'
import {
  chatLinkRequiresApiKey,
  chatLinkRequiresAgentConfig,
  resolveChatUrl,
  type ChatAgentConfig,
} from '@/features/chat/lib/chat-links'
import { getUserGroups, getUserModels } from '@/features/playground/api'
import { getServerErrorMessage } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

export const Route = createFileRoute('/_authenticated/chat/$chatId')({
  loader: async ({ params }) => {
    if (!Number.isInteger(Number(params.chatId))) {
      throw redirect({ to: '/dashboard' })
    }
  },
  component: ChatRouteComponent,
})

function ChatRouteComponent() {
  const { t } = useTranslation()
  const { chatId } = Route.useParams()
  const { chatPresets, serverAddress } = useChatPresets()
  const userId = useAuthStore((state) => state.auth.user?.id)
  const preset = useMemo(() => {
    const index = Number(chatId)
    if (!Number.isInteger(index)) return undefined
    return chatPresets[index]
  }, [chatId, chatPresets])

  const isWebLink = preset?.type === 'web'

  const requiresActiveKey = useMemo(() => {
    if (!preset || !isWebLink) return false
    return chatLinkRequiresApiKey(preset.url ?? '')
  }, [isWebLink, preset])

  const {
    data: activeKey,
    isPending,
    isError,
    error,
  } = useActiveChatKey(Boolean(preset && requiresActiveKey))

  const requiresAgentConfig = Boolean(
    isWebLink && preset && chatLinkRequiresAgentConfig(preset.url)
  )
  const agentCatalog = useQuery({
    queryKey: ['chat-agent-config', userId, serverAddress],
    enabled: Boolean(requiresAgentConfig && activeKey && userId),
    staleTime: 5 * 60 * 1000,
    retry: false,
    meta: { errorToast: false },
    queryFn: async (): Promise<ChatAgentConfig> => {
      const groups = await getUserGroups()
      if (!groups.length) {
        throw new Error(t('No available groups found for this chat link.'))
      }
      const modelsByGroup = Object.fromEntries(
        await Promise.all(
          groups.map(async (group) => {
            const models = await getUserModels(group.value)
            return [group.value, models.map((model) => model.value)] as const
          })
        )
      )
      return {
        baseUrl: serverAddress,
        defaultGroup: groups[0].value,
        groups,
        modelsByGroup,
      }
    },
  })

  const iframeSrc = useMemo(() => {
    if (!preset || !isWebLink) return ''
    if (requiresActiveKey && !activeKey) return ''
    if (requiresAgentConfig && !agentCatalog.data) return ''
    return resolveChatUrl({
      template: preset.url,
      apiKey: requiresActiveKey ? activeKey : undefined,
      serverAddress,
      agentConfig: agentCatalog.data,
    })
  }, [
    activeKey,
    agentCatalog.data,
    isWebLink,
    preset,
    requiresActiveKey,
    requiresAgentConfig,
    serverAddress,
  ])

  if (!preset) {
    return (
      <div className='flex h-full flex-col items-center justify-center gap-4 p-6 text-center'>
        <MessageCircleWarning className='text-muted-foreground h-12 w-12' />
        <div className='space-y-1'>
          <h2 className='text-lg font-semibold'>
            {t('Chat preset not found')}
          </h2>
          <p className='text-muted-foreground'>
            {t('The requested chat preset does not exist or has been removed.')}
          </p>
        </div>
        <Button variant='outline' render={<Link to='/dashboard' />}>
          {t('Return to dashboard')}
        </Button>
      </div>
    )
  }

  if (!isWebLink) {
    return (
      <div className='flex h-full flex-col items-center justify-center gap-4 p-6 text-center'>
        <MessageCircleWarning className='text-muted-foreground h-12 w-12' />
        <div className='space-y-1'>
          <h2 className='text-lg font-semibold'>{t('Use sidebar shortcut')}</h2>
          <p className='text-muted-foreground'>
            {preset.name}{' '}
            {t(
              'opens in an external client. Trigger it from the sidebar or API key actions to launch the configured application.'
            )}
          </p>
        </div>
        <Button variant='outline' render={<Link to='/dashboard' />}>
          {t('Return to dashboard')}
        </Button>
      </div>
    )
  }

  if (
    requiresActiveKey &&
    (isPending || (!isError && requiresAgentConfig && agentCatalog.isPending))
  ) {
    return (
      <LoadingState
        className='h-full'
        size='lg'
        message={t('Preparing your chat link…')}
      />
    )
  }

  if (requiresAgentConfig && agentCatalog.isError) {
    return (
      <ErrorState
        title={t('Unable to open chat')}
        description={getServerErrorMessage(agentCatalog.error)}
        onRetry={() => void agentCatalog.refetch()}
      />
    )
  }

  if (requiresActiveKey && (isError || !activeKey || !iframeSrc)) {
    const message =
      error instanceof Error
        ? error.message
        : 'Unable to generate chat link. Please check your API keys.'
    return (
      <div className='flex h-full flex-col items-center justify-center p-6'>
        <Alert variant='destructive' className='max-w-xl'>
          <AlertTitle>{t('Unable to open chat')}</AlertTitle>
          <AlertDescription>{message}</AlertDescription>
        </Alert>
      </div>
    )
  }

  if (!requiresActiveKey && !iframeSrc) {
    return (
      <div className='flex h-full flex-col items-center justify-center p-6'>
        <Alert variant='destructive' className='max-w-xl'>
          <AlertTitle>{t('Unable to open chat')}</AlertTitle>
          <AlertDescription>
            {t(
              'Unable to generate chat link. Please contact your administrator.'
            )}
          </AlertDescription>
        </Alert>
      </div>
    )
  }

  return (
    <iframe
      src={iframeSrc}
      key={iframeSrc}
      className='h-full w-full border-0'
      allow='camera; microphone'
      // oxlint-disable-next-line react/iframe-missing-sandbox -- Administrator-configured cross-origin workbenches require scripts and origin storage.
      sandbox='allow-scripts allow-same-origin allow-forms allow-downloads allow-modals allow-popups'
      referrerPolicy='no-referrer'
      title={`Chat preset: ${preset.name}`}
    />
  )
}
