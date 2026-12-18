<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { Events } from '@wailsio/runtime'
import AppSidebar from './components/AppSidebar.vue'
import Icon from './components/Icon.vue'
import ImportResourceModal from './components/ImportResourceModal.vue'
import InstanceSettingsModal from './components/InstanceSettingsModal.vue'
import * as Launcher from '../bindings/mc-launcher/uiapp/wails/launcherservice'
import type { BackupInfo, Instance as ApiInstance, InstanceInput, RuntimeSource, RuntimeState, Settings, WorldInfo } from '../bindings/mc-launcher/uiapp/wails/models'
import type { Instance, InstanceIcon } from './types'

interface TaskProgress {
  taskId: string
  instanceId: string
  stage: string
  done: number
  total: number
  bytesDone: number
  bytesTotal: number
  speed: string
  eta: string
  message: string
}

interface TaskResult {
  taskId: string
  kind: string
  instanceId: string
  ok: boolean
  canceled: boolean
  message: string
  source?: string
  host?: string
  attempt?: number
  errorKind?: string
  url?: string
  data?: unknown
}

interface LocalScanResult {
  counts?: {
    total: number
    copy: number
    skipValid: number
    skipInvalid: number
    missing: number
    invalid: number
  }
}

interface TaskFailure {
  message: string
  kind: string
  source: string
  host: string
  attempt: number
  errorKind: string
  url: string
}

interface ProcessState {
  running: boolean
  pid: number
  logPath: string
  exitCode: number
  finished: boolean
  message: string
  crashReport: string
}

const theme = ref<'dark' | 'light'>('dark')
const player = ref('Steve')
const appVersion = ref('0.0.1')
const displayVersion = computed(() => {
  const value = appVersion.value.trim()
  if (!value) return 'v—'
  return value.startsWith('v') ? value : `v${value}`
})
const toast = ref('')
let toastTimer: ReturnType<typeof setTimeout> | undefined

const instances = ref<Instance[]>([])
const selectedId = ref('')
const loading = ref(true)
const preparing = ref(false)
const taskId = ref('')
const progress = ref({ stage: '', done: 0, total: 0, bytesDone: 0, bytesTotal: 0, speed: '', eta: '', message: '' })
const processState = ref<ProcessState>({ running: false, pid: 0, logPath: '', exitCode: 0, finished: false, message: '未启动', crashReport: '' })
const errorMessage = ref('')
const taskFailure = ref<TaskFailure | null>(null)
const logs = ref<string[]>([])
const showLogs = ref(false)
const logPaused = ref(false)
const logBox = ref<HTMLElement | null>(null)
let processTimer: ReturnType<typeof setInterval> | undefined
let logTimer: ReturnType<typeof setInterval> | undefined
let exitNotice = ''
const prepared = new Set<string>()
let offProgress: (() => void) | undefined
let offDone: (() => void) | undefined
let offFailed: (() => void) | undefined

const showCreate = ref(false)
const creating = ref(false)
const draft = ref<InstanceInput>(emptyDraft())

const showDelete = ref(false)
const deleteData = ref(false)
const deleteConfirm = ref('')
const deleting = ref(false)

const settings = ref<Settings | null>(null)
const showSettings = ref(false)
const savingSettings = ref(false)
const settingsDraft = ref<Settings>(emptySettings())
const runtimeStates = ref<RuntimeState[]>([])
const runtimeSources = ref<RuntimeSource[]>([])
const hostPlatform = computed(() => runtimeStates.value[0]?.platform || '')
const visibleRuntimeSources = computed(() => runtimeSources.value.filter((source) => !hostPlatform.value || source.platform === hostPlatform.value))
const showFirstRun = ref(false)
const firstRunName = ref('Steve')
const firstRunUuid = ref('')

const showImport = ref(false)
const showInstanceSettings = ref(false)

const showSaves = ref(false)
const worlds = ref<WorldInfo[]>([])
const backups = ref<BackupInfo[]>([])
const backupNote = ref('')
const savesLoading = ref(false)

const versionOptions = [
  { id: '1.21.11', label: '1.21.11 · 最新正式版' },
  { id: '1.20.4', label: '1.20.4 · 稳定版' },
  { id: '1.16.5', label: '1.16.5 · 经典版' },
  { id: '1.12.2', label: '1.12.2 · 旧版' },
]
const versionQuery = ref('')
const filteredVersions = computed(() => {
  const q = versionQuery.value.trim().toLowerCase()
  return q ? versionOptions.filter((version) => version.id.includes(q) || version.label.toLowerCase().includes(q)) : versionOptions
})
const draftJava = computed(() => javaMajor(draft.value.versionId))

const emptyInstance: Instance = {
  id: '',
  name: '尚未创建实例',
  playerName: '',
  version: '—',
  java: 0,
  status: 'missing',
  world: '创建第一个实例',
  icon: 'grass',
  memoryMB: 2048,
  autoBackup: true,
  backupKeep: 5,
}

const selected = computed<Instance>(
  () => instances.value.find((inst) => inst.id === selectedId.value) || instances.value[0] || emptyInstance,
)
const hasSelection = computed(() => Boolean(selected.value.id))
const progressPercent = computed(() => {
  if (progress.value.total <= 0) return 0
  return Math.min(100, Math.round((progress.value.done / progress.value.total) * 100))
})

function emptyDraft(): InstanceInput {
  return {
    name: '',
    playerName: '',
    versionId: '1.16.5',
    javaPath: '',
    maxMemoryMB: 2048,
    autoBackup: true,
    backupKeep: 5,
  }
}

function emptySettings(): Settings {
  return {
    playerName: 'Steve',
    playerUuid: '',
    firstRun: true,
    concurrency: 8,
    logKeep: 10,
    theme: 'system',
    trayIconStyle: 'color',
    downloadSource: 'auto',
  }
}

function javaMajor(version: string): number {
  const match = /^1\.(\d+)/.exec(version)
  if (!match) return 21
  const minor = Number(match[1])
  if (minor <= 16) return 8
  if (minor <= 20) return 17
  return 21
}

function mapInstance(api: ApiInstance): Instance {
  return {
    id: api.id,
    name: api.name,
    playerName: api.playerName || '',
    version: api.versionId,
    java: javaMajor(api.versionId),
    status: prepared.has(api.id) ? 'ready' : 'missing',
    world: api.world || '新的世界',
    icon: (api.icon as InstanceIcon) || 'grass',
    memoryMB: api.maxMemoryMB,
    autoBackup: api.autoBackup,
    backupKeep: api.backupKeep,
  }
}

function readError(err: unknown): string {
  return err instanceof Error ? err.message : String(err)
}

function showToast(message: string) {
  toast.value = message
  if (toastTimer) clearTimeout(toastTimer)
  toastTimer = setTimeout(() => {
    toast.value = ''
  }, 3200)
}

function formatBytes(bytes: number): string {
  if (!bytes) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB']
  const index = Math.min(units.length - 1, Math.floor(Math.log(bytes) / Math.log(1024)))
  return `${(bytes / 1024 ** index).toFixed(index === 0 ? 0 : 1)} ${units[index]}`
}

async function refresh(selectID?: string) {
  try {
    const list = await Launcher.ListInstances()
    instances.value = (list || []).map(mapInstance)
    if (selectID) selectedId.value = selectID
    if (!instances.value.some((inst) => inst.id === selectedId.value)) {
      selectedId.value = instances.value[0]?.id || ''
    }
    const current = instances.value.find((inst) => inst.id === selectedId.value)
    if (current && current.status !== 'ready') {
      prefetchInBackground(current.id)
    }
  } catch (err) {
    showToast('读取实例失败：' + readError(err))
  } finally {
    loading.value = false
  }
}

function prefetchInBackground(id: string) {
  void Launcher.PrefetchRuntime(id).catch(() => {
    // Background prefetch is best-effort; Prepare reports real errors.
  })
}

function stopPolling() {
  if (processTimer) clearInterval(processTimer)
  if (logTimer) clearInterval(logTimer)
  processTimer = undefined
  logTimer = undefined
}

async function refreshProcess(id: string) {
  try {
    const state = await Launcher.InstanceProcess(id)
    processState.value = state
    if (!state.running && state.finished) {
      stopPolling()
      if (exitNotice !== id + ':' + state.exitCode) {
        exitNotice = id + ':' + state.exitCode
        showToast(state.crashReport ? `游戏异常退出（${state.exitCode}），已检测到 hs_err 日志` : `游戏已退出（${state.exitCode}）`)
      }
    }
  } catch {
    // Process state is best-effort; logs still show the launcher log.
  }
}

async function refreshLogs(id: string) {
  if (logPaused.value) return
  try {
    logs.value = (await Launcher.LogTail(id, 200)) || []
  } catch {
    logs.value = []
  }
  if (showLogs.value) {
    await nextTick()
    if (logBox.value) logBox.value.scrollTop = logBox.value.scrollHeight
  }
}

function startPolling(id: string) {
  stopPolling()
  void refreshProcess(id)
  void refreshLogs(id)
  processTimer = setInterval(() => void refreshProcess(id), 1000)
  logTimer = setInterval(() => void refreshLogs(id), 200)
}

function resetProcessState() {
  stopPolling()
  processState.value = { running: false, pid: 0, logPath: '', exitCode: 0, finished: false, message: '未启动', crashReport: '' }
  logs.value = []
  logPaused.value = false
  exitNotice = ''
}

function pauseLogRefresh() {
  logPaused.value = true
}

function resumeLogRefresh() {
  logPaused.value = false
  if (selectedId.value) void refreshLogs(selectedId.value)
}

function toggleLogPause() {
  if (logPaused.value) resumeLogRefresh()
  else pauseLogRefresh()
}

function onLogScroll(event: Event) {
  const el = event.target as HTMLElement
  if (el.scrollTop + el.clientHeight < el.scrollHeight - 8) {
    logPaused.value = true
  }
}

function fallbackCopy(text: string): boolean {
  const area = document.createElement('textarea')
  area.value = text
  area.setAttribute('readonly', '')
  area.style.position = 'fixed'
  area.style.left = '-9999px'
  area.style.top = '0'
  document.body.appendChild(area)
  area.select()
  let ok = false
  try {
    ok = document.execCommand('copy')
  } finally {
    document.body.removeChild(area)
  }
  return ok
}

async function copyLogs() {
  let lines = logs.value
  if (selectedId.value) {
    try {
      const full = await Launcher.LogTail(selectedId.value, 2000)
      if (full?.length) lines = full
    } catch {
      // Use the currently displayed lines if the larger tail is unavailable.
    }
  }
  const text = lines.join('\n')
  if (!text) {
    showToast('暂无日志')
    return
  }
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
      showToast('日志已复制')
      return
    }
  } catch {
    // Fall through to the selection-based copy path for older WebViews.
  }
  showToast(fallbackCopy(text) ? '日志已复制' : '复制失败，请手动选择文本')
}

async function autoVerify(id: string) {
  if (selectedId.value !== id) return
  if (preparing.value || processState.value.running) return
  if (!instances.value.some((inst) => inst.id === id)) return
  let local = false
  try {
    local = await Launcher.HasLocalVersion(id)
  } catch {
    // Fall back to the online prepare path when the local check is unavailable.
  }
  if (local) await onLocalVerify(id)
  else await onPrepare()
}

async function onLocalVerify(id: string) {
  try {
    const task = await Launcher.VerifyLocal(id)
    taskId.value = task
    preparing.value = true
    errorMessage.value = ''
    taskFailure.value = null
    progress.value = { stage: '本地校验', done: 0, total: 0, bytesDone: 0, bytesTotal: 0, speed: '', eta: '', message: '' }
    consumePending(task)
  } catch (err) {
    errorMessage.value = '本地校验失败：' + readError(err)
    taskFailure.value = null
  }
}

async function enterSelectedInstance() {
  if (!selectedId.value) return
  await refreshProcess(selectedId.value)
  if (processState.value.running) {
    startPolling(selectedId.value)
    return
  }
  await refreshLogs(selectedId.value)
  await autoVerify(selectedId.value)
}

async function selectInstance(id: string) {
  if (id !== selectedId.value) {
    selectedId.value = id
    resetProcessState()
  }
  await enterSelectedInstance()
}

function onNew() {
  draft.value = emptyDraft()
  showCreate.value = true
}

function openImport() {
  showImport.value = true
}

function openInstanceSettings() {
  if (!hasSelection.value) return
  showInstanceSettings.value = true
}

function onImported(payload: { instanceId: string; verified: boolean; missing: number; invalid: number }) {
  if (payload.instanceId) {
    if (payload.verified) {
      prepared.add(payload.instanceId)
      errorMessage.value = ''
      taskFailure.value = null
    } else {
      prepared.delete(payload.instanceId)
    }
  }
  void refresh()
  if (payload.verified) showToast('离线资源导入完成，本地校验通过')
  else if (payload.missing || payload.invalid) showToast(`离线资源已导入，仍有 ${payload.missing + payload.invalid} 个文件未通过校验`)
  else showToast('离线资源导入完成')
}

async function onCreate() {
  const name = draft.value.name.trim()
  if (!name) {
    showToast('请填写实例名称')
    return
  }
  if (draft.value.maxMemoryMB < 512 || draft.value.maxMemoryMB > 3072) {
    showToast('最大内存需在 512–3072 MB 之间')
    return
  }
  creating.value = true
  try {
    const created = await Launcher.CreateInstance({ ...draft.value, name })
    showCreate.value = false
    await refresh(created.id)
    await enterSelectedInstance()
    showToast('实例已创建')
  } catch (err) {
    showToast(readError(err))
  } finally {
    creating.value = false
  }
}

function openDelete() {
  if (!hasSelection.value) return
  if (processState.value.running) {
    showToast('游戏运行中，请先停止游戏')
    return
  }
  if (preparing.value) {
    showToast('实例有任务进行中，请先取消或等待完成')
    return
  }
  deleteData.value = false
  deleteConfirm.value = ''
  showDelete.value = true
}

async function onDeleteInstance() {
  if (!hasSelection.value) return
  const inst = selected.value
  if (deleteData.value && deleteConfirm.value.trim() !== inst.name) {
    showToast('请输入实例名称以确认彻底删除')
    return
  }
  deleting.value = true
  try {
    await Launcher.DeleteInstance(inst.id, deleteData.value)
    showDelete.value = false
    stopPolling()
    resetProcessState()
    await refresh()
    await enterSelectedInstance()
    showToast(deleteData.value ? '实例及数据已删除' : '实例已移到废纸篓')
  } catch (err) {
    showToast('删除失败：' + readError(err))
  } finally {
    deleting.value = false
  }
}

function clearTaskFailure() {
  errorMessage.value = ''
  taskFailure.value = null
}

async function retryFailure() {
  const kind = taskFailure.value?.kind
  if (kind === 'runtime') {
    await openSettings()
    showToast('请在设置中重新安装运行时')
    return
  }
  clearTaskFailure()
  if (kind === 'launch') {
    await onLaunch()
  } else {
    await onPrepare()
  }
}

async function copyFailureURL() {
  const url = taskFailure.value?.url
  if (!url) {
    showToast('没有可复制的下载链接')
    return
  }
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(url)
      showToast('下载链接已复制')
      return
    }
  } catch {
    // Fall through to the selection-based copy path.
  }
  showToast(fallbackCopy(url) ? '下载链接已复制' : '复制失败，请手动选择')
}

async function onPrepare() {
  if (!hasSelection.value) {
    onNew()
    return
  }
  try {
    const id = await Launcher.Prepare(selected.value.id)
    taskId.value = id
    consumePending(id)
    preparing.value = true
    clearTaskFailure()
    progress.value = { stage: '启动任务', done: 0, total: 0, bytesDone: 0, bytesTotal: 0, speed: '', eta: '', message: '' }
  } catch (err) {
    errorMessage.value = '准备失败：' + readError(err)
    showToast(errorMessage.value)
  }
}

async function onCancel() {
  if (!taskId.value) return
  try {
    await Launcher.CancelTask(taskId.value)
    showToast('正在取消，已完成文件会保留')
  } catch (err) {
    showToast(readError(err))
  }
}

async function onReveal() {
  if (!hasSelection.value) return
  try {
    await Launcher.RevealInstance(selected.value.id)
  } catch (err) {
    showToast('打开目录失败：' + readError(err))
  }
}

async function previewFirstRunUUID() {
  try {
    firstRunUuid.value = await Launcher.PreviewUUID(firstRunName.value)
  } catch {
    firstRunUuid.value = ''
  }
}

async function onFirstRunSave() {
  const name = firstRunName.value.trim()
  if (!name) {
    showToast('请填写角色名')
    return
  }
  try {
    const saved = await Launcher.SaveSettings({
      ...(settings.value || emptySettings()),
      playerName: name,
    })
    settings.value = saved
    player.value = saved.playerName
    showFirstRun.value = false
    showToast('离线身份已创建')
  } catch (err) {
    showToast(readError(err))
  }
}

async function refreshSaves() {
  if (!hasSelection.value) return
  savesLoading.value = true
  try {
    worlds.value = (await Launcher.ListWorlds(selected.value.id)) || []
    backups.value = (await Launcher.ListBackups(selected.value.id)) || []
  } catch (err) {
    showToast('读取存档失败：' + readError(err))
  } finally {
    savesLoading.value = false
  }
}

async function openSaves() {
  if (!hasSelection.value) {
    showToast('请先创建实例')
    return
  }
  showSaves.value = true
  await refreshSaves()
}

async function onRenameWorld(world: WorldInfo) {
  const name = window.prompt('新的世界名称', world.name)
  if (!name || name.trim() === world.name) return
  try {
    await Launcher.RenameWorld(selected.value.id, world.dirName, name.trim())
    await refreshSaves()
    showToast('世界已重命名')
  } catch (err) {
    showToast('重命名失败：' + readError(err))
  }
}

async function onDeleteWorld(world: WorldInfo) {
  if (!window.confirm(`删除世界「${world.name}」？将移动到废纸篓。`)) return
  try {
    await Launcher.DeleteWorld(selected.value.id, world.dirName)
    await refreshSaves()
    showToast('世界已移到废纸篓')
  } catch (err) {
    showToast('删除失败：' + readError(err))
  }
}

async function onOpenWorld(world: WorldInfo) {
  try {
    await Launcher.OpenWorld(selected.value.id, world.dirName)
  } catch (err) {
    showToast('打开世界失败：' + readError(err))
  }
}

async function onCreateBackup() {
  try {
    await Launcher.CreateBackup(selected.value.id, backupNote.value.trim())
    backupNote.value = ''
    await refreshSaves()
    showToast('备份已创建')
  } catch (err) {
    showToast('备份失败：' + readError(err))
  }
}

async function onRestoreBackup(backup: BackupInfo) {
  if (!window.confirm(`恢复备份 ${backup.createdAt}？当前存档会先自动备份。`)) return
  try {
    await Launcher.RestoreBackup(selected.value.id, backup.path)
    await refreshSaves()
    showToast('存档已恢复')
  } catch (err) {
    showToast('恢复失败：' + readError(err))
  }
}

async function onExportWorld(world: WorldInfo) {
  try {
    const dest = await Launcher.ExportWorld(selected.value.id, world.dirName)
    showToast('已导出到 ' + dest)
  } catch (err) {
    showToast('导出失败：' + readError(err))
  }
}

async function onImportWorld() {
  const path = window.prompt('输入 zip 文件的绝对路径')
  if (!path) return
  try {
    await Launcher.ImportWorld(selected.value.id, path.trim())
    await refreshSaves()
    showToast('世界已导入')
  } catch (err) {
    showToast('导入失败：' + readError(err))
  }
}

async function refreshMetadata() {
  try {
    showToast(await Launcher.RefreshMetadata())
  } catch (err) {
    showToast('刷新元数据失败：' + readError(err))
  }
}

async function openUpdateDownload() {
  try {
    await Launcher.OpenUpdateDownload()
  } catch (err) {
    showToast('打开更新下载失败：' + readError(err))
  }
}

async function openSettings() {
  settingsDraft.value = settings.value ? { ...settings.value } : emptySettings()
  showSettings.value = true
  await refreshRuntime()
}

async function refreshRuntime() {
  try {
    runtimeStates.value = (await Launcher.RuntimeStatus()) || []
    runtimeSources.value = (await Launcher.RuntimeSources()) || []
  } catch {
    runtimeStates.value = []
    runtimeSources.value = []
  }
}

async function installRuntime(source: RuntimeSource) {
  try {
    const id = await Launcher.InstallRuntimeSource(source.id)
    taskId.value = id
    consumePending(id)
    preparing.value = true
    clearTaskFailure()
    progress.value = { stage: '下载运行时', done: 0, total: 0, bytesDone: 0, bytesTotal: 0, speed: '', eta: '', message: source.label }
    showToast('开始下载 ' + source.label)
  } catch (err) {
    showToast('安装运行时失败：' + readError(err))
  }
}

async function removeRuntime(state: RuntimeState) {
  if (!window.confirm(`删除已安装的 ${state.component}？`)) return
  try {
    await Launcher.RemoveRuntime(state.component)
    await refreshRuntime()
    showToast('运行时已删除')
  } catch (err) {
    showToast('删除运行时失败：' + readError(err))
  }
}

async function onSaveSettings() {
  savingSettings.value = true
  try {
    const saved = await Launcher.SaveSettings({ ...settingsDraft.value })
    settings.value = saved
    player.value = saved.playerName
    theme.value = saved.theme === 'light' ? 'light' : 'dark'
    showSettings.value = false
    showToast('设置已保存')
  } catch (err) {
    showToast(readError(err))
  } finally {
    savingSettings.value = false
  }
}

function toggleTheme() {
  theme.value = theme.value === 'dark' ? 'light' : 'dark'
}

function onNav(page: string) {
  if (page === 'saves') void openSaves()
  else if (page === 'settings') openSettings()
  else {
    logPaused.value = false
    showLogs.value = true
    if (selectedId.value) void refreshLogs(selectedId.value)
  }
}

async function onLaunch() {
  if (!hasSelection.value) {
    onNew()
    return
  }
  if (processState.value.running) {
    await onStop()
    return
  }
  try {
    const id = await Launcher.LaunchInstance(selected.value.id)
    taskId.value = id
    consumePending(id)
    preparing.value = true
    clearTaskFailure()
    progress.value = { stage: '启动游戏', done: 0, total: 0, bytesDone: 0, bytesTotal: 0, speed: '', eta: '', message: '' }
    showToast('正在准备并启动游戏')
  } catch (err) {
    errorMessage.value = '启动失败：' + readError(err)
    showToast(errorMessage.value)
  }
}

async function onStop() {
  if (!hasSelection.value) return
  try {
    await Launcher.StopInstance(selected.value.id)
    showToast('正在停止游戏')
    await refreshProcess(selected.value.id)
  } catch (err) {
    showToast('停止失败：' + readError(err))
  }
}

const pendingResults = new Map<string, TaskResult>()

function rememberPending(result: TaskResult) {
  if (!result.taskId) return
  pendingResults.set(result.taskId, result)
  if (pendingResults.size > 20) pendingResults.delete(pendingResults.keys().next().value as string)
}

function consumePending(taskIdValue: string) {
  const result = pendingResults.get(taskIdValue)
  if (!result) return
  pendingResults.delete(taskIdValue)
  if (result.ok) handleTaskDone(result)
  else handleTaskFailed(result)
}

function handleTaskDone(result: TaskResult) {
  preparing.value = false
  taskId.value = ''
  if (result.kind === 'launch') {
    if (result.instanceId) startPolling(result.instanceId)
    showToast('游戏已启动')
    return
  }
  if (result.kind === 'runtime') {
    void refreshRuntime()
    showToast('运行时已安装')
    return
  }
  if (result.kind === 'verify-local') {
    const counts = (result.data as LocalScanResult | undefined)?.counts
    const invalid = (counts?.invalid || 0) + (counts?.skipInvalid || 0)
    const missing = counts?.missing || 0
    const ok = !!counts && missing === 0 && invalid === 0
    if (result.instanceId) {
      if (ok) prepared.add(result.instanceId)
      else prepared.delete(result.instanceId)
    }
    errorMessage.value = ok ? '' : `本地校验未通过：缺失 ${missing} 个，无效 ${invalid} 个文件`
    taskFailure.value = null
    progress.value = { ...progress.value, stage: '完成', done: progress.value.total, message: ok ? '本地校验通过' : '本地校验未通过' }
    void refresh()
    showToast(ok ? '本地校验通过' : errorMessage.value)
    return
  }
  if (result.instanceId) prepared.add(result.instanceId)
  progress.value = { ...progress.value, stage: '完成', done: progress.value.total, message: '资源准备完成' }
  void refresh()
  showToast('资源准备完成')
}

function handleTaskFailed(result: TaskResult) {
  preparing.value = false
  taskId.value = ''
  const prefix = result.kind === 'launch' ? '启动失败：' : result.kind === 'runtime' ? '运行时安装失败：' : result.kind === 'verify-local' ? '本地校验失败：' : '准备失败：'
  errorMessage.value = result.canceled ? '已取消，已完成文件保留' : prefix + result.message
  taskFailure.value = result.canceled ? null : {
    message: result.message,
    kind: result.kind,
    source: result.source || '',
    host: result.host || '',
    attempt: result.attempt || 0,
    errorKind: result.errorKind || '',
    url: result.url || '',
  }
  showToast(errorMessage.value)
}

onMounted(async () => {
  offProgress = Events.On('task:progress', (event) => {
    const p = event.data as TaskProgress
    if (!taskId.value || p.taskId !== taskId.value) return
    preparing.value = true
    progress.value = {
      stage: p.stage,
      done: p.done,
      total: p.total,
      bytesDone: p.bytesDone,
      bytesTotal: p.bytesTotal,
      speed: p.speed,
      eta: p.eta,
      message: p.message,
    }
  })
  offDone = Events.On('task:done', (event) => {
    const result = event.data as TaskResult
    if (!taskId.value || result.taskId !== taskId.value) {
      rememberPending(result)
      return
    }
    handleTaskDone(result)
  })
  offFailed = Events.On('task:failed', (event) => {
    const result = event.data as TaskResult
    if (!taskId.value || result.taskId !== taskId.value) {
      rememberPending(result)
      return
    }
    handleTaskFailed(result)
  })

  try {
    appVersion.value = await Launcher.Version()
  } catch {
    // Keep the build-time fallback when the binding is unavailable.
  }
  try {
    const loaded = await Launcher.GetSettings()
    settings.value = loaded
    if (loaded.playerName) player.value = loaded.playerName
    if (loaded.theme === 'light') theme.value = 'light'
    if (loaded.firstRun) {
      firstRunName.value = loaded.playerName
      showFirstRun.value = true
      await previewFirstRunUUID()
    }
  } catch {
    // Defaults are usable when settings are not yet persisted.
  }
  await refresh()
  await enterSelectedInstance()
})

onBeforeUnmount(() => {
  offProgress?.()
  offDone?.()
  offFailed?.()
  stopPolling()
  if (toastTimer) clearTimeout(toastTimer)
})
</script>

<template>
  <div class="app-window" :data-theme="theme">
    <header class="titlebar">
      <div class="titlebar-title">MC-Launcher <span>·</span> 离线单机启动器</div>
      <div class="titlebar-actions">
        <span class="demo-pill">{{ displayVersion }} · 本地实例</span>
        <button
          type="button"
          class="icon-btn"
          :aria-label="theme === 'dark' ? '切换浅色主题' : '切换深色主题'"
          @click="toggleTheme"
        >
          <Icon :name="theme === 'dark' ? 'sun' : 'moon'" />
        </button>
      </div>
    </header>

    <div class="app-body">
      <AppSidebar
        :instances="instances"
        :selected-id="selectedId"
        :player="player"
        :app-version="displayVersion"
        @select="selectInstance"
        @new="onNew"
        @nav="onNav"
      />

      <main class="main">
        <header class="page-head">
          <div>
            <div class="crumb">实例 <span>/</span> {{ hasSelection ? selected.name : '未创建' }}</div>
            <h1>{{ hasSelection ? selected.name : '欢迎使用 MC-Launcher' }}</h1>
            <div class="subline">
              <template v-if="hasSelection">
                {{ selected.version }} · 原版 · Java {{ selected.java }}
                <span class="dot-sep">·</span>{{ selected.memoryMB }} MB
              </template>
              <template v-else>创建一个实例，准备版本、运行时与资源</template>
            </div>
          </div>
          <div class="head-actions">
            <span v-if="processState.running" class="status-pill is-ready">
              <span class="dot"></span>游戏运行中 · PID {{ processState.pid }}
            </span>
            <span v-else-if="hasSelection" class="status-pill" :class="selected.status === 'ready' ? 'is-ready' : 'is-warn'">
              <span class="dot"></span>{{ selected.status === 'ready' ? '运行时就绪' : '资源待准备' }}
            </span>
            <span v-else class="status-pill is-warn"><span class="dot"></span>尚未创建实例</span>
            <button type="button" class="btn btn-sm" @click="onNav('logs')">
              <Icon name="terminal" />日志
            </button>
            <button type="button" class="icon-btn" aria-label="打开实例目录" :disabled="!hasSelection" @click="onReveal">
              <Icon name="folder" />
            </button>
          </div>
        </header>

        <div v-if="errorMessage" class="runtime-banner failure-banner" role="alert">
          <div class="failure-main">
            <strong>{{ errorMessage }}</strong>
            <small v-if="taskFailure" class="failure-meta">
              <span v-if="taskFailure.source">源：{{ taskFailure.source === 'china' ? '国内镜像' : taskFailure.source === 'official' ? '官方源' : taskFailure.source }}</span>
              <span v-if="taskFailure.host">主机：{{ taskFailure.host }}</span>
              <span v-if="taskFailure.attempt">尝试：第 {{ taskFailure.attempt }} 次</span>
              <span v-if="taskFailure.errorKind">类型：{{ taskFailure.errorKind }}</span>
            </small>
          </div>
          <div class="failure-actions">
            <button type="button" class="btn btn-sm" @click="retryFailure">重试</button>
            <button v-if="taskFailure?.url" type="button" class="btn btn-sm" @click="copyFailureURL">复制链接</button>
            <button type="button" class="btn btn-sm" @click="openSettings">切换下载源</button>
          </div>
        </div>

        <section class="hero">
          <div class="hero-copy">
            <div class="eyebrow" :class="{ 'is-warn': hasSelection && selected.status !== 'ready' }">
              <span class="pulse"></span>
              <template v-if="!hasSelection">开始使用</template>
              <template v-else-if="processState.running">游戏运行中</template>
              <template v-else-if="preparing">正在准备启动</template>
              <template v-else-if="selected.status === 'ready'">准备就绪</template>
              <template v-else>资源待准备</template>
            </div>
            <h2>{{ hasSelection ? selected.world : '创建第一个实例' }}</h2>
            <p v-if="hasSelection">
              版本 {{ selected.version }} · 原版 · Java {{ selected.java }}。启动前{{ selected.autoBackup ? '会自动备份存档' : '不会自动备份' }}，运行时由启动器托管。
            </p>
            <p v-else>本地单机、离线身份。创建实例后按版本准备客户端、库文件与资源，不依赖第三方启动器。</p>
            <div v-if="hasSelection" class="hero-meta">
              <span class="chip mono"><Icon name="cpu" />Java {{ selected.java }}</span>
              <span class="chip mono"><Icon name="disk" />{{ selected.memoryMB }} MB</span>
              <span class="chip"><Icon name="backup" />{{ selected.autoBackup ? '启动前自动备份' : '手动备份' }}</span>
              <span class="chip"><Icon name="user" />{{ player }}</span>
            </div>
            <div class="hero-actions">
              <template v-if="hasSelection">
                <button v-if="processState.running" type="button" class="btn btn-primary btn-lg" @click="onStop">
                  <Icon name="stop" fill />停止游戏
                </button>
                <button v-else type="button" class="btn btn-primary btn-lg" :disabled="preparing" @click="onLaunch">
                  <Icon name="play" fill />启动游戏
                </button>
                <button v-if="selected.status !== 'ready'" type="button" class="btn" :disabled="preparing" @click="onPrepare">
                  <Icon name="download" />准备资源
                </button>
                <button v-else type="button" class="btn" :disabled="preparing" @click="onPrepare">
                  <Icon name="shield" />校验资源
                </button>
                <button type="button" class="btn btn-ghost" @click="onReveal"><Icon name="folder" />打开目录</button>
                <button type="button" class="btn btn-ghost" @click="openInstanceSettings"><Icon name="settings" />实例设置</button>
                <button type="button" class="btn btn-ghost" @click="openImport"><Icon name="download" />导入离线资源</button>
              </template>
              <template v-else>
                <button type="button" class="btn btn-primary btn-lg" @click="onNew">
                  <Icon name="plus" />新建实例
                </button>
                <button type="button" class="btn btn-ghost" @click="openInstanceSettings"><Icon name="settings" />实例设置</button>
                <button type="button" class="btn btn-ghost" @click="openImport"><Icon name="download" />导入离线资源</button>
              </template>
            </div>
          </div>
          <div class="hero-art">
            <svg viewBox="0 0 320 200" preserveAspectRatio="xMidYMid slice" aria-hidden="true">
              <defs>
                <linearGradient id="vueSky" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0" stop-color="#1b2c34" />
                  <stop offset="0.55" stop-color="#3e5a4a" />
                  <stop offset="1" stop-color="#8a9c63" />
                </linearGradient>
              </defs>
              <rect width="320" height="200" fill="url(#vueSky)" />
              <circle cx="252" cy="46" r="26" fill="#d8ad5a" opacity="0.14" />
              <circle cx="252" cy="46" r="14" fill="#e7c06a" />
              <g fill="#dfe8df" opacity="0.14">
                <rect x="36" y="42" width="44" height="7" />
                <rect x="50" y="35" width="22" height="7" />
                <rect x="196" y="72" width="54" height="7" />
              </g>
              <path d="M0 116 L34 94 L62 106 L96 82 L128 102 L160 88 L192 108 L226 90 L260 104 L292 86 L320 100 L320 200 L0 200Z" fill="#26392a" />
              <path d="M0 132 L42 114 L78 126 L120 104 L158 124 L198 108 L238 126 L278 110 L320 124 L320 200 L0 200Z" fill="#35502f" />
              <g fill="#476b3a">
                <rect x="26" y="146" width="48" height="16" />
                <rect x="26" y="146" width="48" height="5" fill="#6fbf5a" />
                <rect x="104" y="154" width="64" height="20" />
                <rect x="104" y="154" width="64" height="6" fill="#6fbf5a" />
                <rect x="212" y="142" width="44" height="14" />
                <rect x="212" y="142" width="44" height="4" fill="#6fbf5a" />
              </g>
              <g fill="#6b4a2f">
                <rect x="30" y="162" width="40" height="10" />
                <rect x="110" y="174" width="52" height="10" />
                <rect x="216" y="156" width="36" height="10" />
              </g>
              <g>
                <rect x="176" y="132" width="6" height="22" fill="#5a3d27" />
                <rect x="166" y="118" width="26" height="18" fill="#4f8f3c" />
                <rect x="171" y="112" width="16" height="10" fill="#5fa848" />
              </g>
              <rect width="320" height="200" fill="#000" opacity="0.08" />
            </svg>
            <div class="art-caption">
              <strong>{{ hasSelection ? selected.world : '新的世界' }}</strong>
              <span>{{ hasSelection ? selected.version + ' · 生存模式' : '离线单机' }}</span>
            </div>
          </div>
        </section>

        <section v-if="preparing" class="progress-card" aria-live="polite">
          <div class="progress-head">
            <div>
              <strong>{{ progress.stage || '准备中' }}</strong>
              <span v-if="progress.message" class="progress-message">{{ progress.message }}</span>
            </div>
            <b>{{ progressPercent }}%</b>
          </div>
          <div class="progress-track"><i :style="{ width: progressPercent + '%' }"></i></div>
          <div class="progress-meta">
            <span>{{ progress.done }} / {{ progress.total }} 个文件</span>
            <span>{{ formatBytes(progress.bytesDone) }} / {{ formatBytes(progress.bytesTotal) }}</span>
            <span v-if="progress.speed">{{ progress.speed }}</span>
            <span v-if="progress.eta">剩余 {{ progress.eta }}</span>
            <button type="button" class="btn btn-sm" @click="onCancel">取消</button>
          </div>
        </section>

        <div class="quick-grid">
          <div class="quick-card">
            <div class="quick-top"><Icon name="cpu" />Java 运行时</div>
            <div class="quick-value">{{ hasSelection ? 'Java ' + selected.java : '自动选择' }}</div>
            <div class="quick-sub">
              <template v-if="hasSelection">
                {{ selected.status === 'ready' ? '已解析 · 启动器托管' : '准备时按版本解析 8 / 17 / 21' }}
              </template>
              <template v-else>创建实例后按版本解析</template>
            </div>
            <div class="quick-actions">
              <span class="chip" :class="selected.status === 'ready' ? 'is-accent' : 'is-warn'">
                {{ selected.status === 'ready' ? '托管 / 系统' : '未准备' }}
              </span>
              <button type="button" class="btn btn-sm" @click="onNav('settings')">查看</button>
            </div>
          </div>
          <div class="quick-card">
            <div class="quick-top"><Icon name="backup" />存档备份</div>
            <div class="quick-value">{{ hasSelection ? selected.backupKeep + ' 份' : '—' }}</div>
            <div class="quick-sub">
              {{ hasSelection ? (selected.autoBackup ? '启动前自动备份 · 超出后清理最旧' : '未开启自动备份') : '创建实例后配置' }}
            </div>
            <div class="quick-actions">
              <span class="chip mono">{{ hasSelection ? selected.memoryMB + ' MB 内存' : '—' }}</span>
              <button type="button" class="btn btn-sm" @click="onNav('saves')">管理</button>
            </div>
          </div>
          <div class="quick-card">
            <div class="quick-top"><Icon name="shield" />完整性</div>
            <div class="quick-value">{{ progress.total ? progress.total.toLocaleString() : '—' }}</div>
            <div class="quick-sub">
              {{ progress.total ? '本次准备对象 · SHA-1 校验' : (loading ? '正在读取实例…' : '准备后显示对象数') }}
            </div>
            <div class="quick-actions">
              <span class="chip" :class="selected.status === 'ready' ? 'is-accent' : ''">
                {{ selected.status === 'ready' ? '已校验' : '待校验' }}
              </span>
              <button type="button" class="btn btn-sm" :disabled="!hasSelection || preparing" @click="onPrepare">校验</button>
            </div>
          </div>
        </div>

        <div class="lower-grid">
          <section class="panel">
            <div class="panel-head">
              <div><h2>最近日志</h2><p>启动后显示 · 200ms 增量轮询</p></div>
              <button type="button" class="btn btn-sm" @click="onNav('logs')"><Icon name="terminal" />打开日志</button>
            </div>
            <div class="log-mini" :class="{ 'log-empty': logs.length === 0 }">
              <span v-if="logs.length === 0">启动游戏后，这里会显示最近 4 行日志。</span>
              <div v-for="(line, index) in logs.slice(-4)" :key="index" class="log-line log-raw">{{ line }}</div>
            </div>
          </section>
          <section class="panel">
            <div class="panel-head"><div><h2>实例信息</h2><p>共享资源与独立目录</p></div></div>
            <div class="kv">
              <div class="kv-row"><span>版本 JSON</span><b>versions/{{ selected.version }}/{{ selected.version }}.json</b></div>
              <div class="kv-row"><span>实例目录</span><b>~/Library/…/instances/{{ selected.id || '—' }}</b></div>
              <div class="kv-row"><span>游戏目录</span><b>…/instances/{{ selected.id || '—' }}/game</b></div>
              <div class="kv-row"><span>实例 ID</span><b>{{ selected.id || '—' }}</b></div>
            </div>
            <div class="panel-foot panel-foot-actions">
              <button type="button" class="btn btn-sm" :disabled="!hasSelection" @click="onReveal"><Icon name="folder" />打开目录</button>
              <button type="button" class="btn btn-sm btn-danger" :disabled="!hasSelection || processState.running || preparing" @click="openDelete">
                <Icon name="trash" />删除实例
              </button>
            </div>
          </section>
        </div>
      </main>
    </div>

    <div v-if="showSaves" class="modal-backdrop" @click.self="showSaves = false">
      <div class="modal modal-saves" role="dialog" aria-modal="true" aria-labelledby="saves-title">
        <header class="modal-head">
          <h2 id="saves-title">存档与备份</h2>
          <button type="button" class="icon-btn" aria-label="关闭" @click="showSaves = false"><Icon name="close" /></button>
        </header>
        <div class="save-toolbar">
          <input v-model="backupNote" maxlength="80" placeholder="手动备份备注（可选）" />
          <button type="button" class="btn btn-sm" @click="onCreateBackup"><Icon name="backup" />新建备份</button>
          <button type="button" class="btn btn-sm" @click="onImportWorld"><Icon name="download" />导入 zip</button>
        </div>
        <div class="save-grid">
          <section class="save-column">
            <h3>世界 <span>{{ worlds.length }}</span></h3>
            <div v-if="savesLoading" class="save-empty">正在读取…</div>
            <div v-else-if="worlds.length === 0" class="save-empty">还没有世界。进入游戏创建世界后会显示在这里。</div>
            <div v-for="world in worlds" :key="world.dirName" class="save-row">
              <div class="save-main">
                <strong>{{ world.name }}</strong>
                <small>{{ world.mode || '未知模式' }} · {{ world.version || '未知版本' }} · {{ formatBytes(world.sizeBytes) }}</small>
                <small v-if="world.error" class="save-error">{{ world.error }}</small>
              </div>
              <div class="save-actions">
                <button type="button" class="btn btn-sm" @click="onOpenWorld(world)">打开</button>
                <button type="button" class="btn btn-sm" @click="onRenameWorld(world)">重命名</button>
                <button type="button" class="btn btn-sm" @click="onExportWorld(world)">导出</button>
                <button type="button" class="btn btn-sm" @click="onDeleteWorld(world)">删除</button>
              </div>
            </div>
          </section>
          <section class="save-column">
            <h3>备份 <span>{{ backups.length }}</span></h3>
            <div v-if="backups.length === 0" class="save-empty">还没有备份。</div>
            <div v-for="backup in backups" :key="backup.path" class="save-row">
              <div class="save-main">
                <strong>{{ backup.kind }} · {{ backup.note || '无备注' }}</strong>
                <small>{{ backup.createdAt.replace('T', ' ').slice(0, 19) }} · {{ formatBytes(backup.sizeBytes) }}</small>
              </div>
              <div class="save-actions">
                <button type="button" class="btn btn-sm" @click="onRestoreBackup(backup)">恢复</button>
              </div>
            </div>
          </section>
        </div>
        <div class="modal-actions">
          <button type="button" class="btn" @click="showSaves = false">关闭</button>
        </div>
      </div>
    </div>

    <div v-if="showDelete" class="modal-backdrop" @click.self="showDelete = false">
      <div class="modal modal-delete" role="dialog" aria-modal="true" aria-labelledby="delete-title">
        <header class="modal-head">
          <h2 id="delete-title">删除实例</h2>
          <button type="button" class="icon-btn" aria-label="关闭" @click="showDelete = false"><Icon name="close" /></button>
        </header>
        <div class="modal-form">
          <p class="modal-copy">当前实例：<b>{{ selected.name }}</b></p>
          <label class="delete-option" :class="{ 'is-selected': !deleteData }">
            <input v-model="deleteData" type="radio" :value="false" />
            <span>
              <b>安全删除（推荐）</b>
              <small>先归档存档，再把实例移到废纸篓；可从废纸篓恢复。</small>
            </span>
          </label>
          <label class="delete-option" :class="{ 'is-selected': deleteData, 'is-danger': deleteData }">
            <input v-model="deleteData" type="radio" :value="true" />
            <span>
              <b>彻底删除实例和数据</b>
              <small>删除世界/存档、备份、日志、natives、instance.json；不可恢复。</small>
            </span>
          </label>
          <div v-if="deleteData" class="delete-warning" role="alert">
            <strong>此操作不可撤销</strong>
            <span>共享的 ~/.minecraft 资源和其他实例不会被删除。</span>
            <label class="field">
              <span>请输入实例名称「{{ selected.name }}」以确认</span>
              <input v-model="deleteConfirm" :placeholder="selected.name" autofocus />
            </label>
          </div>
          <div class="modal-actions">
            <button type="button" class="btn" @click="showDelete = false">取消</button>
            <button
              type="button"
              class="btn"
              :class="deleteData ? 'btn-danger' : 'btn-primary'"
              :disabled="deleting || (deleteData && deleteConfirm.trim() !== selected.name)"
              @click="onDeleteInstance"
            >
              {{ deleting ? '删除中…' : deleteData ? '彻底删除' : '删除到废纸篓' }}
            </button>
          </div>
        </div>
      </div>
    </div>

    <div v-if="showFirstRun" class="modal-backdrop">
      <div class="modal" role="dialog" aria-modal="true" aria-labelledby="first-run-title">
        <header class="modal-head">
          <h2 id="first-run-title">首次启动</h2>
        </header>
        <form class="modal-form" @submit.prevent="onFirstRunSave">
          <p class="modal-copy">离线单机不需要账号。角色名只保存在本机，用于生成固定的离线 UUID。</p>
          <label class="field">
            <span>角色名</span>
            <input v-model="firstRunName" maxlength="16" autofocus @input="previewFirstRunUUID" />
            <small>3–16 位字母、数字或下划线</small>
          </label>
          <div class="field">
            <span>离线 UUID</span>
            <code class="uuid-preview">{{ firstRunUuid || '—' }}</code>
            <small>同一名字始终得到同一 UUID；改名会生成新身份。</small>
          </div>
          <div class="modal-actions">
            <button type="submit" class="btn btn-primary">开始使用</button>
          </div>
        </form>
      </div>
    </div>

    <div v-if="showCreate" class="modal-backdrop" @click.self="showCreate = false">
      <div class="modal" role="dialog" aria-modal="true" aria-labelledby="create-title">
        <header class="modal-head">
          <h2 id="create-title">新建实例</h2>
          <button type="button" class="icon-btn" aria-label="关闭" @click="showCreate = false"><Icon name="close" /></button>
        </header>
        <form class="modal-form" @submit.prevent="onCreate">
          <label class="field">
            <span>实例名称</span>
            <input v-model="draft.name" maxlength="32" placeholder="例如：生存 1.16.5" autofocus />
            <small>1–32 个字符</small>
          </label>
          <label class="field">
            <span>搜索版本</span>
            <input v-model="versionQuery" placeholder="输入版本号或标签" />
          </label>
          <label class="field">
            <span>游戏版本</span>
            <select v-model="draft.versionId">
              <option v-for="version in filteredVersions" :key="version.id" :value="version.id">{{ version.label }}</option>
            </select>
            <small>{{ draft.versionId }} · Java {{ draftJava }} · 原版</small>
          </label>
          <label class="field">
            <span>最大内存</span>
            <input v-model.number="draft.maxMemoryMB" type="number" min="512" max="3072" step="256" />
            <small>512–3072 MB；目标机 8 GB，建议 2048</small>
          </label>
          <label class="field-check">
            <input v-model="draft.autoBackup" type="checkbox" />
            <span>启动前自动备份存档</span>
          </label>
          <div class="modal-actions">
            <button type="button" class="btn" @click="showCreate = false">取消</button>
            <button type="submit" class="btn btn-primary" :disabled="creating">{{ creating ? '创建中…' : '创建实例' }}</button>
          </div>
        </form>
      </div>
    </div>

    <div v-if="showSettings" class="modal-backdrop" @click.self="showSettings = false">
      <div class="modal modal-settings" role="dialog" aria-modal="true" aria-labelledby="settings-title">
        <header class="modal-head">
          <h2 id="settings-title">设置</h2>
          <button type="button" class="icon-btn" aria-label="关闭" @click="showSettings = false"><Icon name="close" /></button>
        </header>
        <form class="modal-form" @submit.prevent="onSaveSettings">
          <label class="field">
            <span>离线角色名</span>
            <input v-model="settingsDraft.playerName" maxlength="16" />
            <small>3–16 位字母、数字或下划线；用于离线 UUID</small>
          </label>
          <div class="field">
            <span>离线 UUID</span>
            <code class="uuid-preview">{{ settingsDraft.playerUuid || settings?.playerUuid || '保存后生成' }}</code>
            <small>同一角色名始终得到同一 UUID；改名会生成新身份。</small>
          </div>
          <div class="field-row">
            <label class="field">
              <span>并发下载</span>
              <input v-model.number="settingsDraft.concurrency" type="number" min="1" max="32" />
            </label>
            <label class="field">
              <span>日志保留</span>
              <input v-model.number="settingsDraft.logKeep" type="number" min="1" max="50" />
            </label>
          </div>
          <label class="field">
            <span>主题</span>
            <select v-model="settingsDraft.theme">
              <option value="system">跟随系统</option>
              <option value="dark">深色</option>
              <option value="light">浅色</option>
            </select>
          </label>
          <label class="field">
            <span>托盘图标</span>
            <select v-model="settingsDraft.trayIconStyle">
              <option value="color">彩色</option>
              <option value="mono">黑白</option>
            </select>
            <small>关闭主界面后程序保留在菜单栏；点击托盘图标可重新打开。</small>
          </label>
          <label class="field">
            <span>下载源</span>
            <select v-model="settingsDraft.downloadSource">
              <option value="auto">自动（国内镜像优先，失败回退官方）</option>
              <option value="china">国内镜像</option>
              <option value="official">官方源</option>
            </select>
            <small>切换只影响新任务；正在进行的准备/启动继续使用开始时的源。</small>
          </label>
          <div class="field">
            <span>运行时管理</span>
            <div class="runtime-list">
              <div v-for="state in runtimeStates" :key="state.component" class="runtime-row">
                <div>
                  <strong>{{ state.component }} · Java {{ state.major }}</strong>
                  <small>{{ state.status === 'ready' ? '已安装' : '未安装' }} · {{ state.source || '—' }}</small>
                </div>
                <button v-if="state.status === 'ready'" type="button" class="btn btn-sm" :disabled="preparing" @click="removeRuntime(state)">删除</button>
              </div>
            </div>
            <div class="runtime-sources">
              <small v-if="hostPlatform" class="mono">当前架构：{{ hostPlatform }}</small>
              <div v-for="source in visibleRuntimeSources" :key="source.id" class="runtime-row">
                <div>
                  <strong>{{ source.label }}</strong>
                  <small>{{ source.version }} · {{ source.note }}</small>
                  <small class="mono">SHA-256 {{ source.sha256.slice(0, 10) }}…</small>
                  <small v-if="source.mirrorUrls?.length" class="mono">国内镜像：可用</small>
                  <small class="mono source-url">{{ source.url }}</small>
                </div>
                <button type="button" class="btn btn-sm" :disabled="preparing" @click="installRuntime(source)">安装</button>
              </div>
            </div>
            <small>来源：Adoptium Temurin；免安装 JRE，详见 docs/Java运行时下载地址.md。安装后按版本自动匹配；不再提供 OSS 地址配置。Java 8 仅 x64，Apple Silicon 请用 17+。</small>
          </div>
          <div class="field">
            <span>关于</span>
            <small>MC-Launcher {{ displayVersion }} · Wails v3.1.0 · Go 1.26.10 · Vue 3.5 / Vite 8</small>
            <div style="display: flex; gap: 6px; margin-top: 8px; flex-wrap: wrap">
              <button type="button" class="btn btn-sm" @click="refreshMetadata">刷新内置元数据</button>
              <button type="button" class="btn btn-sm" @click="openUpdateDownload">手动下载更新</button>
            </div>
          </div>
          <div class="modal-actions">
            <button type="button" class="btn" @click="showSettings = false">取消</button>
            <button type="submit" class="btn btn-primary" :disabled="savingSettings">{{ savingSettings ? '保存中…' : '保存设置' }}</button>
          </div>
        </form>
      </div>
    </div>

    <InstanceSettingsModal
      v-if="showInstanceSettings && hasSelection"
      :instance-id="selected.id"
      :version="selected.version"
      :name="selected.name"
      @close="showInstanceSettings = false"
      @saved="showToast('实例设置已保存')"
    />

    <ImportResourceModal
      v-if="showImport"
      :version="hasSelection ? selected.version : ''"
      :instance-id="selectedId"
      @close="showImport = false"
      @imported="onImported"
    />

    <div v-if="showLogs" class="modal-backdrop" @click.self="showLogs = false">
      <div class="modal modal-logs" role="dialog" aria-modal="true" aria-labelledby="logs-title">
        <header class="modal-head">
          <h2 id="logs-title">游戏日志</h2>
          <button type="button" class="icon-btn" aria-label="关闭" @click="showLogs = false"><Icon name="close" /></button>
        </header>
        <pre
          ref="logBox"
          class="log-full"
          tabindex="0"
          aria-label="游戏日志，可选择和复制"
          @mousedown="pauseLogRefresh"
          @focus="pauseLogRefresh"
          @keydown="pauseLogRefresh"
          @scroll="onLogScroll"
        >{{ logs.length ? logs.join('\n') : '暂无日志。启动游戏后这里会显示 latest.log 的末尾内容。' }}</pre>
        <div class="log-toolbar">
          <span class="log-hint">{{ logPaused ? '已暂停刷新，可选择文本' : '实时刷新中；拖动选择会自动暂停' }}</span>
          <div class="log-actions">
            <button type="button" class="btn btn-sm" @click="toggleLogPause">{{ logPaused ? '继续刷新' : '暂停刷新' }}</button>
            <button type="button" class="btn btn-sm" :disabled="logs.length === 0" @click="copyLogs">复制全部</button>
            <button type="button" class="btn btn-sm" @click="showLogs = false">关闭</button>
          </div>
        </div>
      </div>
    </div>

    <div v-if="toast" class="toast" role="status" aria-live="polite">
      <Icon name="check" />{{ toast }}
    </div>
  </div>
</template>
