<script setup lang="ts">
import { ChevronDown, ChevronRight, Copy, Gauge, Globe, KeyRound, LifeBuoy, LoaderCircle, Megaphone, MoreHorizontal, Pencil, RefreshCw, Trash2 } from '@lucide/vue'
import { computed, useTemplateRef } from 'vue'
import { useI18n } from 'vue-i18n'

import SubscriptionQuota from '@/components/main/SubscriptionQuota.vue'
import { useClock } from '@/composables/useClock'
import { useServerLatency } from '@/composables/useServerLatency'
import { useVirtualRows } from '@/composables/useVirtualRows'
import { Button, Flag, Menu, MenuItem, MenuSeparator, vTooltip } from '@/components/ui'
import { formatAgo, latencyTone, serverTitle } from '@/lib/format'
import { webLink } from '@/lib/provider'
import type { Group, Server } from '@/platform/core-types'
import { GroupManual } from '@/platform/core-types'

const props = defineProps<{ group: Group; servers: Server[]; selected: string; picking?: string; open: boolean; updating: boolean }>()
const emit = defineEmits<{
  toggle: []
  pick: [id: string]
  update: []
  test: []
  copyLink: []
  openUrl: [url: string]
  linkAgain: []
  rename: []
  remove: []
}>()

const { t, locale } = useI18n()
const { latencyOf, latencyHint } = useServerLatency()
const now = useClock(60_000)

// A group of the user's has no provider: no quota, no update and no link. A subscription whose link was saved on
// another computer takes the link again instead of an update.
const manual = computed(() => props.group.kind === GroupManual)
const lost = computed(() => !manual.value && !!props.group.need?.length)
const used = computed(() => props.group.upload + props.group.download)
// What the provider tells with the subscription: a message, its site and its support.
const announce = computed(() => props.group.announce.trim())
const webPage = computed(() => webLink(props.group.webPageUrl))
const support = computed(() => webLink(props.group.supportUrl))
const summary = computed(() => {
  const servers = t('servers.count', props.group.servers)
  if (manual.value) return t('list.manualGroup', { servers })
  if (lost.value) return t('list.needsLink', { servers })
  if (!props.group.updatedAt) return t('list.groupNever', { servers })
  return t('list.group', { servers, when: formatAgo(props.group.updatedAt, now.value, locale.value) })
})

const { visible, before, after, start } = useVirtualRows(useTemplateRef<HTMLElement>('rowsRoot'), computed(() => props.servers), 42)
const toneClass = { good: 'text-ok', mid: 'text-warn', bad: 'text-bad', none: 'text-t3' }
function latencyText(latency: number): string {
  if (latency === 0) return t('ping.untested')
  return latency < 0 ? t('ping.none') : t('ping.ms', { n: latency })
}
</script>

<template>
  <section class="@container flex-none overflow-hidden rounded-xl border border-line bg-s2" data-testid="server-group">
    <!-- A narrow group, as with the large text, puts the quota under the name rather than squeezing the name. -->
    <div class="flex flex-wrap items-center gap-2 py-[9px] pr-2.5 pl-3">
      <button
        type="button"
        class="flex min-w-0 flex-1 cursor-pointer items-center gap-2.5 text-left"
        :aria-expanded="open"
        @click="emit('toggle')"
      >
        <ChevronDown v-if="open" class="size-4 flex-none text-t2" /><ChevronRight v-else class="size-4 flex-none text-t2" />
        <span class="min-w-0">
          <strong class="block truncate font-semibold" v-tooltip.cut="group.name">{{ group.name }}</strong>
          <small :class="['block truncate text-xs', lost ? 'text-warn' : 'text-t3']">{{ summary }}</small>
        </span>
      </button>
      <SubscriptionQuota
        v-if="!manual && (group.total > 0 || group.expire > 0 || used > 0)"
        :group="group"
        class="w-[196px] @max-[26rem]:order-last @max-[26rem]:w-full @max-[26rem]:pl-[26px]"
      />
      <!-- A narrow window keeps the icon and gives the name its room. -->
      <Button v-if="lost" size="sm" data-testid="group-link-again" @click="emit('linkAgain')">
        <KeyRound /><span class="max-[1079px]:sr-only">{{ t('list.linkAgain') }}</span>
      </Button>
      <Button v-else-if="!manual" variant="ghost" size="icon-sm" :aria-label="t('list.update')" :disabled="updating" @click="emit('update')">
        <RefreshCw :class="updating && 'animate-spin'" />
      </Button>
      <Menu align="end" min-width="240px">
        <template #trigger>
          <Button variant="ghost" size="icon-sm" :aria-label="t(manual ? 'list.groupActions' : 'list.actions')"><MoreHorizontal /></Button>
        </template>
        <MenuItem v-if="lost" @select="emit('linkAgain')"><KeyRound />{{ t('list.linkAgain') }}</MenuItem>
        <MenuItem v-else-if="!manual" :disabled="updating" @select="emit('update')"><RefreshCw />{{ t('list.update') }}</MenuItem>
        <MenuItem @select="emit('test')"><Gauge />{{ t('list.test') }}</MenuItem>
        <MenuItem v-if="!manual && !lost" @select="emit('copyLink')"><Copy />{{ t('list.copyLink') }}</MenuItem>
        <MenuItem @select="emit('rename')"><Pencil />{{ t('list.rename') }}</MenuItem>
        <template v-if="webPage || support">
          <MenuSeparator />
          <MenuItem v-if="webPage" data-testid="group-web-page" @select="emit('openUrl', webPage)"><Globe />{{ t('list.webPage') }}</MenuItem>
          <MenuItem v-if="support" data-testid="group-support" @select="emit('openUrl', support)"><LifeBuoy />{{ t('list.support') }}</MenuItem>
        </template>
        <MenuSeparator />
        <MenuItem danger @select="emit('remove')"><Trash2 />{{ t(manual ? 'list.removeGroup' : 'list.removeSubscription') }}</MenuItem>
      </Menu>
    </div>
    <p v-if="announce" class="flex gap-2 border-t border-line px-3 py-2 text-xs text-t2" data-testid="group-announce">
      <Megaphone class="mt-px size-3.5 flex-none text-act" :aria-label="t('list.announce')" />
      <span v-tooltip.cut="announce" class="line-clamp-3 whitespace-pre-line">{{ announce }}</span>
    </p>
    <div v-if="open" ref="rowsRoot" :style="{ paddingTop: before + 'px', paddingBottom: after + 'px' }">
      <button
        v-for="(server, index) in visible"
        :aria-posinset="start + index + 1"
        :aria-setsize="servers.length"
        :aria-busy="server.id === picking"
        :key="server.id"
        type="button"
        :class="[
          'grid h-[42px] w-full cursor-pointer grid-cols-[30px_1fr_auto_20px] items-center gap-2.5 border-t border-line px-3 text-left',
          server.id === selected || server.id === picking ? 'bg-s4' : 'hover:bg-s3',
        ]"
        data-testid="server"
        :aria-pressed="server.id === selected"
        @click="emit('pick', server.id)"
      >
        <span class="inline-grid h-[22px] w-[30px] place-items-center">
          <Flag v-if="server.country" :code="server.country" class="text-[17px]" />
          <span v-else class="font-mono text-[11px] text-t3">··</span>
        </span>
        <span class="flex min-w-0 items-center gap-2">
          <span class="truncate">{{ serverTitle(server.name, server.country) }}</span>
          <span v-if="server.need?.length" class="flex flex-none" v-tooltip="t('servers.lost')" data-testid="server-lost">
            <KeyRound class="size-3.5 text-warn" :aria-label="t('servers.lost')" />
          </span>
        </span>
        <span
          v-tooltip="latencyHint(server)"
          :class="['font-mono text-[12.5px] font-medium whitespace-nowrap', toneClass[latencyTone(latencyOf(server))]]"
        >
          {{ latencyText(latencyOf(server)) }}
        </span>
        <LoaderCircle v-if="server.id === picking" class="size-4 animate-spin justify-self-end text-act" />
        <span
          v-else
          :class="[
            'size-4 justify-self-end rounded-full border-[1.5px]',
            server.id === selected ? 'border-[5px] border-blue' : 'border-line2',
          ]"
        />
      </button>
    </div>
  </section>
</template>
