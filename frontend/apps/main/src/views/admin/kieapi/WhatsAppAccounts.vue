<template>
  <AdminSplitLayout>
    <template #content>
      <div v-if="!settingsConfigured" class="box mb-5 space-y-4 p-4">
        <div class="flex flex-wrap items-start justify-between gap-3">
          <div>
            <h2 class="text-base font-medium">{{ $t('admin.kieapi.settingsTitle') }}</h2>
            <p class="text-sm text-muted-foreground">{{ $t('admin.kieapi.settingsHelp') }}</p>
          </div>
          <Button type="button" variant="outline" :disabled="savingSettings" @click="saveSettings">
            {{ $t('globals.messages.save') }}
          </Button>
        </div>
        <div class="grid gap-4 md:grid-cols-2">
          <div class="space-y-2">
            <Label>{{ $t('admin.kieapi.baseUrl') }}</Label>
            <Input v-model="settings.base_url" placeholder="https://kieapi.com" />
          </div>
          <div class="space-y-2">
            <Label>{{ $t('admin.kieapi.apiKey') }}</Label>
            <Input
              v-model="settings.api_key"
              type="password"
              autocomplete="new-password"
              :placeholder="settings.api_key_set ? $t('admin.kieapi.secretSaved') : ''"
            />
          </div>
          <div class="space-y-2">
            <Label>{{ $t('admin.kieapi.webhookSecret') }}</Label>
            <Input
              v-model="settings.webhook_secret"
              type="password"
              autocomplete="new-password"
              :placeholder="settings.webhook_secret_set ? $t('admin.kieapi.secretSaved') : ''"
            />
          </div>
          <div class="space-y-2 md:col-span-2">
            <Label>{{ $t('admin.kieapi.webhookUrl') }}</Label>
            <div class="flex flex-col gap-2 sm:flex-row">
              <Input :model-value="settings.webhook_url" readonly />
              <Button type="button" variant="outline" :disabled="registering" @click="registerWebhook">
                {{ $t('admin.kieapi.registerWebhook') }}
              </Button>
            </div>
          </div>
        </div>
      </div>

      <AdminToolbar class="mb-5">
        <template #actions>
          <Button type="button" variant="outline" :disabled="syncing" @click="syncAccounts">
            <RefreshCw class="size-4" :class="{ 'animate-spin': syncing }" />
            {{ $t('admin.kieapi.sync') }}
          </Button>
          <Button type="button" @click="openConnect">
            {{ $t('admin.kieapi.connect') }}
          </Button>
        </template>
      </AdminToolbar>

      <LoadingOverlay :loading="loading" reserve-height>
        <div v-if="!accounts.length" class="box p-6 text-sm text-muted-foreground">
          {{ $t('admin.kieapi.empty') }}
        </div>
        <div v-else class="box overflow-x-auto">
          <table class="w-full text-sm">
            <thead class="border-b text-left text-muted-foreground">
              <tr>
                <th class="px-4 py-3 font-medium">{{ $t('globals.terms.name') }}</th>
                <th class="px-4 py-3 font-medium">{{ $t('admin.kieapi.phone') }}</th>
                <th class="px-4 py-3 font-medium">{{ $t('admin.kieapi.loginMethod') }}</th>
                <th class="px-4 py-3 font-medium">{{ $t('globals.terms.status') }}</th>
                <th class="px-4 py-3 font-medium">{{ $t('admin.kieapi.proxy') }}</th>
                <th class="px-4 py-3 font-medium">{{ $t('globals.terms.inbox') }}</th>
                <th class="px-4 py-3 font-medium">{{ $t('globals.terms.action', 2) }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="account in accounts" :key="account.channel_id" class="border-b last:border-0">
                <td class="px-4 py-3">{{ account.name }}</td>
                <td class="px-4 py-3 font-mono">{{ account.phone_number || '—' }}</td>
                <td class="px-4 py-3">{{ loginMethodLabel(account) }}</td>
                <td class="px-4 py-3">
                  <Badge :variant="statusVariant(account.status)">{{ statusLabel(account) }}</Badge>
                </td>
                <td class="px-4 py-3 font-mono text-xs">{{ account.proxy_summary || '—' }}</td>
                <td class="px-4 py-3">
                  <RouterLink
                    v-if="account.inbox_id"
                    class="link-style"
                    :to="{ name: 'edit-inbox', params: { id: account.inbox_id } }"
                  >
                    {{ account.inbox_name || ('#' + account.inbox_id) }}
                  </RouterLink>
                  <span v-else class="text-muted-foreground">—</span>
                </td>
                <td class="px-4 py-3">
                  <DropdownMenu>
                    <DataTableActionTrigger />
                    <DropdownMenuContent align="end">
                      <DropdownMenuItem
                        v-if="account.status !== 'connected'"
                        @click="openPairing(account)"
                      >
                        {{ $t('admin.kieapi.viewPairing') }}
                      </DropdownMenuItem>
                      <DropdownMenuItem @click="relogin(account)">
                        {{ $t('admin.kieapi.reconnect') }}
                      </DropdownMenuItem>
                      <DropdownMenuItem v-if="account.inbox_id" @click="openInbox(account)">
                        {{ $t('admin.kieapi.openInbox') }}
                      </DropdownMenuItem>
                      <DropdownMenuSeparator />
                      <DropdownMenuItem
                        class="text-destructive focus:text-destructive"
                        @click="confirmDelete(account)"
                      >
                        {{ $t('admin.kieapi.disconnect') }}
                      </DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </LoadingOverlay>

      <div v-if="settingsConfigured" class="box mt-5 p-4">
        <div class="flex flex-wrap items-start justify-between gap-3">
          <div>
            <h2 class="text-base font-medium">{{ $t('admin.kieapi.settingsTitle') }}</h2>
            <p class="text-sm text-muted-foreground">
              {{ settingsOpen ? $t('admin.kieapi.settingsHelp') : $t('admin.kieapi.settingsConfigured') }}
            </p>
          </div>
          <Button type="button" variant="outline" @click="settingsOpen = !settingsOpen">
            {{ settingsOpen ? $t('admin.kieapi.hideSettings') : $t('admin.kieapi.editSettings') }}
          </Button>
        </div>
        <div v-if="settingsOpen" class="mt-4 space-y-4">
          <div class="grid gap-4 md:grid-cols-2">
            <div class="space-y-2">
              <Label>{{ $t('admin.kieapi.baseUrl') }}</Label>
              <Input v-model="settings.base_url" placeholder="https://kieapi.com" />
            </div>
            <div class="space-y-2">
              <Label>{{ $t('admin.kieapi.apiKey') }}</Label>
              <Input
                v-model="settings.api_key"
                type="password"
                autocomplete="new-password"
                :placeholder="settings.api_key_set ? $t('admin.kieapi.secretSaved') : ''"
              />
            </div>
            <div class="space-y-2">
              <Label>{{ $t('admin.kieapi.webhookSecret') }}</Label>
              <Input
                v-model="settings.webhook_secret"
                type="password"
                autocomplete="new-password"
                :placeholder="settings.webhook_secret_set ? $t('admin.kieapi.secretSaved') : ''"
              />
            </div>
            <div class="space-y-2 md:col-span-2">
              <Label>{{ $t('admin.kieapi.webhookUrl') }}</Label>
              <div class="flex flex-col gap-2 sm:flex-row">
                <Input :model-value="settings.webhook_url" readonly />
                <Button type="button" variant="outline" :disabled="registering" @click="registerWebhook">
                  {{ $t('admin.kieapi.registerWebhook') }}
                </Button>
              </div>
            </div>
          </div>
          <div class="flex justify-end">
            <Button type="button" variant="outline" :disabled="savingSettings" @click="saveSettings">
              {{ $t('globals.messages.save') }}
            </Button>
          </div>
        </div>
      </div>

      <Dialog :open="connectOpen" @update:open="onConnectOpen">
        <DialogContent class="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>{{ pairingAccount ? $t('admin.kieapi.pairingTitle') : $t('admin.kieapi.connect') }}</DialogTitle>
            <DialogDescription>{{ $t('admin.kieapi.connectHelp') }}</DialogDescription>
          </DialogHeader>

          <div v-if="!pairingAccount" class="space-y-4">
            <div class="space-y-2">
              <Label>{{ $t('globals.terms.name') }}</Label>
              <Input v-model="form.name" />
            </div>
            <div class="space-y-2">
              <Label>{{ $t('admin.kieapi.loginMethod') }}</Label>
              <Select v-model="form.login">
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="qr">{{ $t('admin.kieapi.loginQr') }}</SelectItem>
                  <SelectItem value="phone">{{ $t('admin.kieapi.loginPhone') }}</SelectItem>
                  <SelectItem value="protocol">{{ $t('admin.kieapi.loginProtocol') }}</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div v-if="form.login === 'phone'" class="space-y-2">
              <Label>{{ $t('admin.kieapi.phone') }}</Label>
              <Input v-model="form.phone_number" placeholder="+12025550123" />
            </div>
            <div v-if="form.login === 'protocol'" class="space-y-2">
              <Label>{{ $t('admin.kieapi.protocolSession') }}</Label>
              <Textarea
                v-model="form.session"
                :rows="5"
                class="font-mono text-xs"
                :placeholder="$t('admin.kieapi.protocolSessionPlaceholder')"
                autocomplete="off"
              />
              <p class="text-xs text-muted-foreground">{{ $t('admin.kieapi.protocolSessionHelp') }}</p>
            </div>
            <div class="grid gap-3 md:grid-cols-2">
              <div class="space-y-2">
                <Label>{{ $t('admin.kieapi.proxyProtocol') }}</Label>
                <Select v-model="form.proxy.protocol">
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="socks5">socks5</SelectItem>
                    <SelectItem value="http">http</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div class="space-y-2">
                <Label>{{ $t('admin.kieapi.proxyHost') }}</Label>
                <Input v-model="form.proxy.host" />
              </div>
              <div class="space-y-2">
                <Label>{{ $t('admin.kieapi.proxyPort') }}</Label>
                <Input v-model.number="form.proxy.port" type="number" />
              </div>
              <div class="space-y-2">
                <Label>{{ $t('admin.kieapi.proxyUsername') }}</Label>
                <Input v-model="form.proxy.username" />
              </div>
              <div class="space-y-2 md:col-span-2">
                <Label>{{ $t('admin.kieapi.proxyPassword') }}</Label>
                <Input v-model="form.proxy.password" type="password" autocomplete="new-password" />
              </div>
            </div>
          </div>

          <div v-else class="space-y-4 text-center">
            <Badge :variant="statusVariant(pairingAccount.status)">{{ statusLabel(pairingAccount) }}</Badge>
            <p v-if="pairingAccount.login_error" class="text-sm text-destructive">{{ pairingAccount.login_error }}</p>
            <p v-if="pairingAccount.login?.instructions" class="text-sm text-muted-foreground">
              {{ pairingAccount.login.instructions }}
            </p>
            <div v-if="loginInputFields.length" class="space-y-4 text-left">
              <div v-for="field in loginInputFields" :key="field.id" class="space-y-2">
                <Label :for="loginFieldId(field)">{{ loginFieldLabel(field) }}</Label>
                <Select v-if="field.type === 'select'" v-model="loginInputs[field.id]">
                  <SelectTrigger :id="loginFieldId(field)">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem v-for="option in field.options || []" :key="option" :value="option">
                      {{ option }}
                    </SelectItem>
                  </SelectContent>
                </Select>
                <Textarea
                  v-else-if="field.id === 'session'"
                  :id="loginFieldId(field)"
                  v-model="loginInputs[field.id]"
                  :rows="5"
                  class="font-mono text-xs"
                  :placeholder="$t('admin.kieapi.protocolSessionPlaceholder')"
                  autocomplete="off"
                />
                <Input
                  v-else
                  :id="loginFieldId(field)"
                  v-model="loginInputs[field.id]"
                  :type="field.type === 'password' ? 'password' : 'text'"
                />
                <p v-if="field.id === 'session'" class="text-xs text-muted-foreground">
                  {{ $t('admin.kieapi.protocolSessionHelp') }}
                </p>
              </div>
              <Button type="button" :disabled="submittingLogin" @click="submitLoginFields">
                {{ $t('admin.kieapi.submitLogin') }}
              </Button>
            </div>
            <template v-else>
              <img
                v-if="qrImage"
                :src="qrImage"
                :alt="$t('admin.kieapi.qrAlt')"
                class="mx-auto h-56 w-56 rounded-md border bg-white p-2"
              />
              <p v-if="pairingAccount.login?.code" class="font-mono text-3xl tracking-widest">
                {{ pairingAccount.login.code }}
              </p>
              <p class="text-sm text-muted-foreground">{{ $t('admin.kieapi.pairingHelp') }}</p>
            </template>
          </div>

          <DialogFooter>
            <Button type="button" variant="outline" @click="closeConnect">{{ $t('globals.messages.cancel') }}</Button>
            <Button v-if="!pairingAccount" type="button" :disabled="creating" @click="createAccount">
              {{ $t('admin.kieapi.connect') }}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <AlertDialog :open="deleteOpen" @update:open="deleteOpen = $event">
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{{ $t('globals.messages.areYouAbsolutelySure') }}</AlertDialogTitle>
            <AlertDialogDescription>{{ $t('admin.kieapi.confirmDisconnect') }}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{{ $t('globals.messages.cancel') }}</AlertDialogCancel>
            <AlertDialogAction @click="deleteAccount">{{ $t('admin.kieapi.disconnect') }}</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </template>
    <template #help>
      <div class="space-y-2">
        <p class="text-sm font-medium">{{ $t('admin.kieapi.title') }}</p>
        <p class="ui-description">{{ $t('admin.kieapi.help') }}</p>
      </div>
    </template>
  </AdminSplitLayout>
</template>

<script setup>
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { RouterLink, useRouter } from 'vue-router'
import QRCode from 'qrcode'
import { RefreshCw } from 'lucide-vue-next'
import AdminSplitLayout from '@main/layouts/admin/AdminSplitLayout.vue'
import AdminToolbar from '@main/layouts/admin/AdminToolbar.vue'
import LoadingOverlay from '@main/components/layout/LoadingOverlay.vue'
import DataTableActionTrigger from '@main/components/datatable/DataTableActionTrigger.vue'
import { Button } from '@shared-ui/components/ui/button'
import { Badge } from '@shared-ui/components/ui/badge'
import { Input } from '@shared-ui/components/ui/input'
import { Label } from '@shared-ui/components/ui/label'
import { Textarea } from '@shared-ui/components/ui/textarea'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator
} from '@shared-ui/components/ui/dropdown-menu'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue
} from '@shared-ui/components/ui/select'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle
} from '@shared-ui/components/ui/dialog'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle
} from '@shared-ui/components/ui/alert-dialog'
import api from '@main/api'
import { EMITTER_EVENTS } from '@main/constants/emitterEvents.js'
import { useEmitter } from '@main/composables/useEmitter'
import { handleHTTPError } from '@shared-ui/utils/http.js'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()
const emitter = useEmitter()
const router = useRouter()

const loading = ref(false)
const savingSettings = ref(false)
const registering = ref(false)
const syncing = ref(false)
const creating = ref(false)
const submittingLogin = ref(false)
const connectOpen = ref(false)
const deleteOpen = ref(false)
const accounts = ref([])
const pairingAccount = ref(null)
const loginInputs = reactive({})
const pendingDelete = ref(null)
const qrImage = ref('')
const settingsOpen = ref(false)
let pollTimer = null

const settingsConfigured = computed(() => settings.api_key_set && settings.webhook_secret_set)

const settings = reactive({
  base_url: 'https://kieapi.com',
  api_key: '',
  api_key_set: false,
  webhook_secret: '',
  webhook_secret_set: false,
  webhook_url: ''
})

const form = reactive({
  name: '',
  login: 'qr',
  phone_number: '',
  session: '',
  proxy: { protocol: 'socks5', host: '', port: 1080, username: '', password: '' }
})

const loginInputFields = computed(() => {
  if (pairingAccount.value?.login?.type !== 'input') return []
  return pairingAccount.value.login.fields || []
})

const toastError = (error) => {
  emitter.emit(EMITTER_EVENTS.SHOW_TOAST, {
    variant: 'destructive',
    description: handleHTTPError(error).message
  })
}

const statusLabel = (account) => {
  if (account.status === 'pending' && account.login) {
    return t('admin.kieapi.status.pairing')
  }
  return t(`admin.kieapi.status.${account.status}`, account.status)
}

const loginMethodLabel = (account) => {
  const labels = {
    qr: t('admin.kieapi.loginQr'),
    phone: t('admin.kieapi.loginPhone'),
    protocol: t('admin.kieapi.loginProtocol')
  }
  return labels[account.login_method] || '—'
}

const loginFieldId = (field) => `kieapi-login-${field.id}`

const loginFieldLabel = (field) => {
  if (field.id === 'session') return t('admin.kieapi.protocolSession')
  return field.name || field.id
}

const clearLoginInputs = () => {
  for (const id of Object.keys(loginInputs)) delete loginInputs[id]
}

const setPairingAccount = (account) => {
  pairingAccount.value = account
  const fields = account?.login?.fields || []
  const ids = new Set(fields.map((field) => field.id))
  for (const id of Object.keys(loginInputs)) {
    if (!ids.has(id)) delete loginInputs[id]
  }
  for (const id of ids) {
    if (!(id in loginInputs)) loginInputs[id] = ''
  }
}

const statusVariant = (status) => {
  if (status === 'connected') return 'default'
  if (status === 'login_required' || status === 'disconnected') return 'destructive'
  return 'secondary'
}

const loadSettings = async () => {
  const resp = await api.getKieAPISettings()
  Object.assign(settings, resp.data.data)
}

const loadAccounts = async () => {
  loading.value = true
  try {
    const resp = await api.getKieAPIAccounts()
    accounts.value = resp.data.data || []
  } catch (error) {
    toastError(error)
  } finally {
    loading.value = false
  }
}

const saveSettings = async () => {
  savingSettings.value = true
  try {
    const resp = await api.updateKieAPISettings({
      base_url: settings.base_url,
      api_key: settings.api_key,
      webhook_secret: settings.webhook_secret
    })
    Object.assign(settings, resp.data.data)
    settingsOpen.value = false
    emitter.emit(EMITTER_EVENTS.SHOW_TOAST, { description: t('globals.messages.savedSuccessfully') })
  } catch (error) {
    toastError(error)
  } finally {
    savingSettings.value = false
  }
}

const registerWebhook = async () => {
  registering.value = true
  try {
    const resp = await api.registerKieAPIWebhook()
    Object.assign(settings, resp.data.data)
    emitter.emit(EMITTER_EVENTS.SHOW_TOAST, { description: t('admin.kieapi.webhookRegistered') })
  } catch (error) {
    toastError(error)
  } finally {
    registering.value = false
  }
}

const syncAccounts = async () => {
  syncing.value = true
  try {
    await api.syncKieAPIAccounts()
    await loadAccounts()
    emitter.emit(EMITTER_EVENTS.SHOW_TOAST, { description: t('admin.kieapi.synced') })
  } catch (error) {
    toastError(error)
  } finally {
    syncing.value = false
  }
}

const resetForm = () => {
  form.name = ''
  form.login = 'qr'
  form.phone_number = ''
  form.session = ''
  form.proxy = { protocol: 'socks5', host: '', port: 1080, username: '', password: '' }
}

const openConnect = () => {
  pairingAccount.value = null
  clearLoginInputs()
  qrImage.value = ''
  resetForm()
  connectOpen.value = true
}

const closeConnect = () => {
  connectOpen.value = false
  clearLoginInputs()
  stopPolling()
}

const onConnectOpen = (open) => {
  connectOpen.value = open
  if (!open) {
    clearLoginInputs()
    stopPolling()
  }
}

const renderQR = async (payload) => {
  if (!payload) {
    qrImage.value = ''
    return
  }
  qrImage.value = await QRCode.toDataURL(payload, { width: 224, margin: 1 })
}

const startPolling = (channelId) => {
  stopPolling()
  pollTimer = setInterval(async () => {
    try {
      const resp = await api.getKieAPIAccount(channelId)
      setPairingAccount(resp.data.data)
      await renderQR(pairingAccount.value?.login?.qr)
      if (pairingAccount.value?.status === 'connected') {
        stopPolling()
        await loadAccounts()
        emitter.emit(EMITTER_EVENTS.SHOW_TOAST, { description: t('admin.kieapi.connected') })
      }
    } catch (error) {
      toastError(error)
    }
  }, 2000)
}

const stopPolling = () => {
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

const createAccount = async () => {
  if (form.login === 'protocol' && !form.session.trim()) {
    emitter.emit(EMITTER_EVENTS.SHOW_TOAST, {
      variant: 'destructive',
      description: t('admin.kieapi.loginFieldRequired', { field: t('admin.kieapi.protocolSession') })
    })
    return
  }
  creating.value = true
  try {
    const resp = await api.createKieAPIAccount({
      name: form.name,
      login: form.login,
      phone_number: form.phone_number,
      session: form.login === 'protocol' ? form.session.trim() : '',
      proxy: { ...form.proxy, port: Number(form.proxy.port) }
    })
    form.session = ''
    setPairingAccount(resp.data.data)
    await renderQR(pairingAccount.value?.login?.qr)
    startPolling(pairingAccount.value.channel_id)
    await loadAccounts()
  } catch (error) {
    toastError(error)
  } finally {
    creating.value = false
  }
}

const openPairing = async (account) => {
  connectOpen.value = true
  clearLoginInputs()
  try {
    const resp = await api.getKieAPIAccount(account.channel_id)
    setPairingAccount(resp.data.data)
    await renderQR(pairingAccount.value?.login?.qr)
    startPolling(account.channel_id)
  } catch (error) {
    toastError(error)
  }
}

const relogin = async (account) => {
  try {
    clearLoginInputs()
    const resp = await api.reloginKieAPIAccount(account.channel_id, account.login_method ? { login: account.login_method } : {})
    setPairingAccount(resp.data.data)
    connectOpen.value = true
    await renderQR(pairingAccount.value?.login?.qr)
    startPolling(account.channel_id)
    await loadAccounts()
  } catch (error) {
    toastError(error)
  }
}

const submitLoginFields = async () => {
  if (!pairingAccount.value) return
  const fields = {}
  for (const field of loginInputFields.value) {
    const value = String(loginInputs[field.id] ?? '').trim()
    if (!value) {
      emitter.emit(EMITTER_EVENTS.SHOW_TOAST, {
        variant: 'destructive',
        description: t('admin.kieapi.loginFieldRequired', { field: loginFieldLabel(field) })
      })
      return
    }
    fields[field.id] = value
  }
  if (!Object.keys(fields).length) return
  const channelId = pairingAccount.value.channel_id
  submittingLogin.value = true
  stopPolling()
  try {
    const resp = await api.submitKieAPILogin(channelId, { fields })
    setPairingAccount(resp.data.data)
    await renderQR(pairingAccount.value?.login?.qr)
    if (pairingAccount.value?.status === 'connected') {
      await loadAccounts()
      emitter.emit(EMITTER_EVENTS.SHOW_TOAST, { description: t('admin.kieapi.connected') })
    } else {
      startPolling(channelId)
    }
  } catch (error) {
    toastError(error)
    startPolling(channelId)
  } finally {
    submittingLogin.value = false
  }
}

const openInbox = (account) => {
  router.push({ name: 'inbox-list' })
  if (account.inbox_id) {
    router.push({ name: 'edit-inbox', params: { id: account.inbox_id } })
  }
}

const confirmDelete = (account) => {
  pendingDelete.value = account
  deleteOpen.value = true
}

const deleteAccount = async () => {
  if (!pendingDelete.value) return
  try {
    await api.deleteKieAPIAccount(pendingDelete.value.channel_id)
    await loadAccounts()
  } catch (error) {
    toastError(error)
  } finally {
    pendingDelete.value = null
    deleteOpen.value = false
  }
}

onMounted(async () => {
  try {
    await loadSettings()
  } catch (error) {
    toastError(error)
  }
  await loadAccounts()
})

onUnmounted(stopPolling)
</script>
