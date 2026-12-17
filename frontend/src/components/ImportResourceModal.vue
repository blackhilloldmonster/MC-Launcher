<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { Events } from '@wailsio/runtime'
import Icon from './Icon.vue'
import * as Launcher from '../../bindings/mc-launcher/uiapp/wails/launcherservice'
import type { ImportPreflight, ImportStatus, ImportRunning, ScanInput } from '../../bindings/mc-launcher/uiapp/wails/models'

interface ScanCounts {
  total: number
  copy: number
  skipValid: number
  skipInvalid: number
  missing: number
  invalid: number
}

interface ScanSummary {
  scanId: string
  sourcePath: string
  targetRoot: string
  mode: string
  versions: string[] | null
  counts: ScanCounts
  bytes: number
  requiredBytes: number
  warnings?: string[] | null
  errors?: string[] | null
}

interface ImportReport {
  copied: number
  skipped: number
  replaced: number
  missing: number
  invalid: number
  bytes: number
  errors?: string[] | null
  reportPath: string
}

interface TaskProgress {
  taskId: string
  kind: string
  stage: string
  done: number
  total: number
  bytesDone: number
  bytesTotal: number
  message: string
}

interface TaskResult {
  taskId: string
  kind: string
  ok: boolean
  canceled: boolean
  message: string
  data?: unknown
}

const props = defineProps<{ version?: string; instanceId?: string }>()
const emit = defineEmits<{
  close: []
  imported: [payload: { instanceId: string; verified: boolean; missing: number; invalid: number }]
}>()

const step = ref(1)
const mode = ref<'dir' | 'zip'>('dir')
const sourcePath = ref('')
const onlyCurrent = ref(true)
const status = ref<ImportStatus | null>(null)
const statusError = ref('')
const scan = ref<ScanSummary | null>(null)
const scanError = ref('')
const scanning = ref(false)
const scanTaskId = ref('')
const scanStage = ref('')
const scanDone = ref(0)
const scanTotal = ref(0)
const scanCurrent = ref('')

const preflight = ref<ImportPreflight | null>(null)
const preflightError = ref('')
const preflightLoading = ref(false)
const policy = ref<'missing' | 'replace'>('missing')
const autoVerify = ref(true)
const importing = ref(false)
const importTaskId = ref('')
const importReport = ref<ImportReport | null>(null)
const importError = ref('')
const importCanceled = ref(false)
const importStage = ref('')
const importDone = ref(0)
const importTotal = ref(0)
const importBytesDone = ref(0)
const importBytesTotal = ref(0)
const importCurrent = ref('')
const verifyLoading = ref(false)
const verifyTaskId = ref('')
const verifyResult = ref<ScanSummary | null>(null)
const verifyError = ref('')
const notice = ref('')

let offProgress: (() => void) | undefined
let offDone: (() => void) | undefined
let offFailed: (() => void) | undefined
let noticeTimer: ReturnType<typeof setTimeout> | undefined
const pendingResults = new Map<string, TaskResult>()

const running = computed<ImportRunning[]>(() => {
  const fromStatus = status.value?.running || []
  if (fromStatus.length) return fromStatus
  return preflight.value?.running || []
})
const runningLabel = computed(() => running.value.map((item) => `「${item.name}${item.versionId ? ' v' + item.versionId : ''}」`).join('、'))
const busy = computed(() => scanning.value || importing.value)
const targetRoot = computed(() => status.value?.targetRoot || scan.value?.targetRoot || '~/.minecraft')
const blocking = computed(() => preflight.value?.blocking || '')
const diskShortfall = computed(() => {
  const pre = preflight.value
  if (!pre) return 0
  return Math.max(0, pre.requiredBytes - pre.freeBytes)
})
const scanPercent = computed(() => (scanTotal.value > 0 ? Math.min(100, Math.round((scanDone.value / scanTotal.value) * 100)) : 0))
const importPercent = computed(() => (importTotal.value > 0 ? Math.min(100, Math.round((importDone.value / importTotal.value) * 100)) : 0))
const writeCount = computed(() => {
  if (!scan.value) return 0
  return scan.value.counts.copy + (policy.value === 'replace' ? scan.value.counts.skipInvalid : 0)
})
const skipCount = computed(() => {
  if (!scan.value) return 0
  return scan.value.counts.skipValid + (policy.value === 'replace' ? 0 : scan.value.counts.skipInvalid)
})
const verifyCounts = computed(() => verifyResult.value?.counts || null)
const verifyMissing = computed(() => (verifyCounts.value?.missing || 0) + (verifyCounts.value?.invalid || 0) + (verifyCounts.value?.skipInvalid || 0))

const scanHint = computed(() => {
  if (running.value.length) return '开始扫描已禁用：请先停止游戏'
  if (!sourcePath.value.trim()) return mode.value === 'dir' ? '开始扫描已禁用：请先选择 .minecraft 目录' : '开始扫描已禁用：请先选择资源包 ZIP'
  if (statusError.value) return '开始扫描已禁用：目标目录不可用'
  return ''
})

const startHint = computed(() => {
  if (running.value.length || blocking.value === 'running') return '开始导入已禁用：请先停止游戏'
  if (preflightLoading.value) return '正在检查磁盘与运行状态…'
  if (blocking.value === 'target') return '开始导入已禁用：目标目录不可写'
  if (blocking.value === 'disk') return `开始导入已禁用：磁盘空间不足，还差 ${formatBytes(diskShortfall.value)}`
  if (preflightError.value) return '开始导入已禁用：' + preflightError.value
  return ''
})
const startHintDanger = computed(() => !!running.value.length || !!blocking.value || !!preflightError.value)

function readError(err: unknown): string {
  return err instanceof Error ? err.message : String(err)
}

function showNotice(message: string) {
  notice.value = message
  if (noticeTimer) clearTimeout(noticeTimer)
  noticeTimer = setTimeout(() => {
    notice.value = ''
  }, 3200)
}

function formatBytes(bytes: number): string {
  if (!bytes || bytes < 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const index = Math.min(units.length - 1, Math.floor(Math.log(bytes) / Math.log(1024)))
  return `${(bytes / 1024 ** index).toFixed(index === 0 ? 0 : 1)} ${units[index]}`
}

async function refreshStatus() {
  statusError.value = ''
  try {
    const value = await Launcher.ImportStatus()
    status.value = value
    if (value.targetError) statusError.value = value.targetError
  } catch (err) {
    statusError.value = readError(err)
  }
}

async function refreshPreflight() {
  if (!scan.value) return
  preflightError.value = ''
  preflightLoading.value = true
  try {
    preflight.value = await Launcher.ImportPreflight(scan.value.scanId)
  } catch (err) {
    preflightError.value = readError(err)
  } finally {
    preflightLoading.value = false
  }
}

function switchMode(next: 'dir' | 'zip') {
  if (mode.value === next) return
  mode.value = next
  sourcePath.value = ''
}

async function chooseSource() {
  try {
    const selected = mode.value === 'dir' ? await Launcher.ChooseImportDirectory() : await Launcher.ChooseImportZip()
    if (selected) sourcePath.value = selected
  } catch (err) {
    showNotice('选择来源失败：' + readError(err))
  }
}

async function openDisk() {
  try {
    await Launcher.OpenStorageSettings()
  } catch (err) {
    showNotice('打开磁盘管理失败：' + readError(err))
  }
}

async function recheck() {
  await refreshStatus()
  if (scan.value) await refreshPreflight()
  showNotice(running.value.length ? '仍在运行：请先停止游戏，再重新检测' : '已重新检测')
}

async function stopAll() {
  try {
    await Launcher.StopAllInstances()
    await refreshStatus()
    if (scan.value) await refreshPreflight()
    showNotice(running.value.length ? '仍有实例在运行，请先停止游戏' : '游戏已停止，已重新检测；可以继续')
  } catch (err) {
    await refreshStatus()
    showNotice('停止失败：' + readError(err))
  }
}

async function startScan() {
  if (running.value.length) return
  if (!sourcePath.value.trim()) return
  scanError.value = ''
  scan.value = null
  preflight.value = null
  verifyResult.value = null
  verifyError.value = ''
  importReport.value = null
  importError.value = ''
  importCanceled.value = false
  step.value = 2
  scanning.value = true
  scanDone.value = 0
  scanTotal.value = 0
  scanCurrent.value = ''
  scanStage.value = '扫描资源'
  const input: ScanInput = {
    sourcePath: sourcePath.value.trim(),
    targetRoot: status.value?.targetRoot || '',
    mode: mode.value === 'dir' ? 'directory' : 'zip',
    versions: onlyCurrent.value && props.version ? [props.version] : [],
  }
  try {
    const id = await Launcher.ScanLocalResources(input)
    scanTaskId.value = id
    consumePending(id)
  } catch (err) {
    scanning.value = false
    scanError.value = readError(err)
  }
}

function goPolicy() {
  if (!scan.value) return
  step.value = 3
  void refreshPreflight()
}

function goBack() {
  if (step.value === 2) step.value = 1
  else if (step.value === 3) step.value = 2
}

async function startImport() {
  if (!scan.value || blocking.value || preflightLoading.value) return
  importing.value = true
  importError.value = ''
  importCanceled.value = false
  importReport.value = null
  verifyResult.value = null
  verifyError.value = ''
  importDone.value = 0
  importTotal.value = 0
  importBytesDone.value = 0
  importBytesTotal.value = scan.value.requiredBytes
  importCurrent.value = ''
  importStage.value = '准备导入'
  step.value = 4
  try {
    const id = await Launcher.StartLocalImport(scan.value.scanId, { overwriteInvalid: policy.value === 'replace' })
    importTaskId.value = id
    consumePending(id)
  } catch (err) {
    importing.value = false
    importError.value = readError(err)
    step.value = 3
    await refreshPreflight()
  }
}

async function cancelScan() {
  if (!scanTaskId.value) return
  try {
    await Launcher.CancelTask(scanTaskId.value)
  } catch (err) {
    showNotice('取消失败：' + readError(err))
  }
}

async function cancelImport() {
  if (!importTaskId.value) return
  try {
    await Launcher.CancelTask(importTaskId.value)
  } catch (err) {
    showNotice('取消失败：' + readError(err))
  }
}

async function startVerify() {
  if (!props.instanceId || verifyLoading.value) return
  verifyLoading.value = true
  verifyError.value = ''
  try {
    const id = await Launcher.VerifyLocal(props.instanceId)
    verifyTaskId.value = id
    consumePending(id)
  } catch (err) {
    verifyLoading.value = false
    verifyError.value = readError(err)
    emit('imported', { instanceId: props.instanceId, verified: false, missing: 0, invalid: 0 })
  }
}

function emitImported() {
  const counts = verifyResult.value?.counts
  const verified = !!counts && counts.missing === 0 && counts.invalid === 0 && counts.skipInvalid === 0
  emit('imported', {
    instanceId: props.instanceId || '',
    verified,
    missing: counts ? counts.missing : 0,
    invalid: counts ? counts.invalid + counts.skipInvalid : 0,
  })
}

function finishImport() {
  importing.value = false
  step.value = 4
  if (autoVerify.value && props.instanceId) {
    void startVerify()
  } else {
    emitImported()
  }
}

function resetForRescan() {
  scanTaskId.value = ''
  importTaskId.value = ''
  verifyTaskId.value = ''
  pendingResults.clear()
  scan.value = null
  scanError.value = ''
  preflight.value = null
  preflightError.value = ''
  preflightLoading.value = false
  importReport.value = null
  importError.value = ''
  importCanceled.value = false
  verifyResult.value = null
  verifyError.value = ''
  verifyLoading.value = false
  pendingResults.clear()
  step.value = 1
  void refreshStatus()
}

function requestClose() {
  if (busy.value) return
  emit('close')
}

function onProgress(event: { data: unknown }) {
  const p = event.data as TaskProgress
  if (p.taskId === scanTaskId.value) {
    scanStage.value = p.stage
    scanDone.value = p.done
    scanTotal.value = p.total
    scanCurrent.value = p.message
    return
  }
  if (p.taskId === importTaskId.value) {
    importStage.value = p.stage
    importDone.value = p.done
    importTotal.value = p.total
    importBytesDone.value = p.bytesDone
    importBytesTotal.value = p.bytesTotal || importBytesTotal.value
    importCurrent.value = p.message
  }
}

function isKnownTask(taskId: string): boolean {
  return taskId === scanTaskId.value || taskId === importTaskId.value || taskId === verifyTaskId.value
}

function consumePending(taskId: string) {
  const result = pendingResults.get(taskId)
  if (!result) return
  pendingResults.delete(taskId)
  if (result.ok) onDone({ data: result })
  else onFailed({ data: result })
}

function onDone(event: { data: unknown }) {
  const result = event.data as TaskResult
  if (!isKnownTask(result.taskId)) {
    pendingResults.set(result.taskId, result)
    if (pendingResults.size > 20) pendingResults.delete(pendingResults.keys().next().value as string)
    return
  }
  if (result.taskId === scanTaskId.value) {
    scanning.value = false
    scan.value = result.data as ScanSummary
    void refreshPreflight()
    return
  }
  if (result.taskId === importTaskId.value) {
    importReport.value = (result.data as ImportReport) || null
    finishImport()
    return
  }
  if (result.taskId === verifyTaskId.value) {
    verifyLoading.value = false
    verifyResult.value = result.data as ScanSummary
    emitImported()
  }
}

function onFailed(event: { data: unknown }) {
  const result = event.data as TaskResult
  if (!isKnownTask(result.taskId)) {
    pendingResults.set(result.taskId, result)
    if (pendingResults.size > 20) pendingResults.delete(pendingResults.keys().next().value as string)
    return
  }
  if (result.taskId === scanTaskId.value) {
    scanning.value = false
    scanError.value = result.canceled ? '扫描已取消，未修改任何文件' : result.message
    return
  }
  if (result.taskId === importTaskId.value) {
    importing.value = false
    importReport.value = (result.data as ImportReport) || null
    importCanceled.value = result.canceled
    importError.value = result.canceled ? '' : result.message
    step.value = 4
    if (result.canceled) showNotice('已取消，已提交文件保留')
    return
  }
  if (result.taskId === verifyTaskId.value) {
    verifyLoading.value = false
    verifyError.value = result.message
    emitImported()
  }
}

onMounted(async () => {
  offProgress = Events.On('task:progress', onProgress)
  offDone = Events.On('task:done', onDone)
  offFailed = Events.On('task:failed', onFailed)
  await refreshStatus()
})

onBeforeUnmount(() => {
  offProgress?.()
  offDone?.()
  offFailed?.()
  if (noticeTimer) clearTimeout(noticeTimer)
})
</script>

<template>
  <div class="modal-backdrop import-backdrop" @click.self="requestClose">
    <div class="modal modal-import" role="dialog" aria-modal="true" aria-labelledby="importTitle">
      <header class="modal-head">
        <div>
          <h2 id="importTitle" tabindex="-1">导入本地资源</h2>
          <p>从另一台电脑的 .minecraft 目录导入，先扫描再写入共享资源目录。</p>
        </div>
        <button type="button" class="icon-btn" aria-label="关闭" :disabled="busy" @click="requestClose">
          <Icon name="close" />
        </button>
      </header>

      <div class="stepper" aria-label="导入步骤">
        <div class="step" :class="{ 'is-active': step === 1, 'is-done': step > 1 }"><span class="step-num">1</span>选择来源</div>
        <div class="step" :class="{ 'is-active': step === 2, 'is-done': step > 2 }"><span class="step-num">2</span>扫描校验</div>
        <div class="step" :class="{ 'is-active': step === 3, 'is-done': step > 3 }"><span class="step-num">3</span>确认策略</div>
        <div class="step" :class="{ 'is-active': step === 4, 'is-done': step === 4 && !importing }"><span class="step-num">4</span>导入完成</div>
      </div>

      <div class="modal-body import-body">
        <div v-if="statusError" class="error-box" role="alert">
          <b>目标目录不可用。</b><br />{{ statusError }}
        </div>

        <!-- Step 1: source -->
        <template v-if="step === 1">
          <div v-if="running.length" class="guard-card" role="alert">
            <div>
              <b>无法继续：有游戏正在运行</b>
              <p>检测到{{ runningLabel }}正在运行。导入会修改共享资源目录 <span class="mono">{{ targetRoot }}</span>，可能造成文件占用或版本不一致。请先停止游戏，再点击「重新检测」。</p>
            </div>
            <div class="guard-actions">
              <button type="button" class="btn btn-sm" @click="stopAll">停止游戏</button>
              <button type="button" class="btn btn-sm" @click="recheck">重新检测</button>
            </div>
          </div>

          <h3 class="section-title">来源类型</h3>
          <p class="section-hint">
            目录导入适合从另一台电脑复制完整 <span class="mono">.minecraft</span>；ZIP 资源包可带 <span class="mono">mcl-import.json</span> 声明版本。
          </p>
          <div class="segmented" role="group" aria-label="来源类型">
            <button type="button" :class="{ 'is-active': mode === 'dir' }" @click="switchMode('dir')">Minecraft 目录</button>
            <button type="button" :class="{ 'is-active': mode === 'zip' }" @click="switchMode('zip')">资源包 ZIP</button>
          </div>

          <div class="path-row">
            <div class="path-box">
              <Icon name="folder" />
              <code>{{ sourcePath || (mode === 'dir' ? '尚未选择目录' : '尚未选择 ZIP') }}</code>
            </div>
            <button type="button" class="btn" :disabled="scanning || importing" @click="chooseSource">选择…</button>
          </div>

          <div class="scope">
            <div class="scope-row">
              <span class="scope-label">导入版本</span>
              <label class="check">
                <input v-model="onlyCurrent" type="checkbox" :disabled="!version" />
                仅导入当前实例版本 <span v-if="version" class="mono">{{ version }}</span>
                <span v-else class="muted">（没有选中实例，将扫描全部版本）</span>
              </label>
            </div>
            <div class="scope-row">
              <span class="scope-label">导入内容</span>
              <div class="chip-row">
                <span class="chip is-accent">assets</span>
                <span class="chip is-accent">libraries</span>
                <span class="chip is-accent">versions</span>
                <span class="chip">存档 / 模组 / 设置：不导入</span>
              </div>
            </div>
          </div>

          <div v-if="mode === 'zip'" class="warning-box">
            <b>ZIP 信任提示：</b>资源包可能包含任意文件。启动器只解压到 staging 并导入 <span class="mono">assets/</span>、<span class="mono">libraries/</span>、<span class="mono">versions/</span>，不会执行包内脚本；路径穿越、符号链接、超大文件和超量条目会拒绝整个包。
          </div>
          <div class="note">
            <b>只读扫描：</b>下一步会读取来源、版本 JSON 和 assets index，不会写入 <span class="mono">{{ targetRoot }}</span>。扫描完成后才会显示可导入、缺失和无效文件数量。
          </div>
        </template>

        <!-- Step 2: scan -->
        <template v-else-if="step === 2">
          <div v-if="scanning" class="scan-progress" aria-live="polite">
            <div class="scan-progress-top">
              <span>{{ scanStage || '正在扫描源目录…' }}</span>
              <span v-if="scanTotal > 0">{{ scanPercent }}%</span>
            </div>
            <div class="bar" :class="{ 'is-indeterminate': scanTotal === 0 }"><i :style="scanTotal > 0 ? { width: scanPercent + '%' } : undefined"></i></div>
            <div class="scan-current mono">{{ scanCurrent || '读取版本 JSON 与资源索引' }}</div>
            <div class="note">扫描只读；取消不会修改任何文件。</div>
          </div>

          <div v-else-if="scanError" class="error-box" role="alert">
            <b>扫描未完成，无法继续。</b><br />{{ scanError }}
            <ul>
              <li>确认源目录包含 <span class="mono">assets/</span>、<span class="mono">libraries/</span>、<span class="mono">versions/</span>。</li>
              <li>检查 <span class="mono">assets/indexes/</span> 下是否有版本对应的 index。</li>
              <li>目标目录：<span class="mono">{{ targetRoot }}</span>；扫描未修改任何文件。</li>
            </ul>
          </div>

          <template v-else-if="scan">
            <div class="report-grid">
              <div class="report-cell is-ok"><small>可导入</small><b>{{ scan.counts.copy.toLocaleString() }}</b></div>
              <div class="report-cell"><small>已存在</small><b>{{ scan.counts.skipValid.toLocaleString() }}</b></div>
              <div class="report-cell is-warn"><small>需替换</small><b>{{ scan.counts.skipInvalid.toLocaleString() }}</b></div>
              <div class="report-cell is-bad"><small>缺失</small><b>{{ scan.counts.missing.toLocaleString() }}</b></div>
              <div class="report-cell is-bad"><small>无效</small><b>{{ scan.counts.invalid.toLocaleString() }}</b></div>
            </div>
            <div class="report-line"><span>来源类型</span><b>{{ scan.mode === 'zip' ? 'ZIP 资源包' : 'Minecraft 目录' }}</b></div>
            <div class="report-line"><span>扫描版本</span><b>{{ (scan.versions || []).join('、') || '全部版本' }}</b></div>
            <div class="report-line"><span>需要空间（最多）</span><b>{{ formatBytes(scan.requiredBytes) }}</b></div>
            <div class="report-line"><span>目标目录</span><b class="mono">{{ scan.targetRoot }}</b></div>
            <div v-if="scan.errors?.length" class="error-box">
              <b>部分版本扫描失败：</b>
              <ul><li v-for="(item, index) in scan.errors" :key="index">{{ item }}</li></ul>
            </div>
            <div v-if="scan.warnings?.length" class="warning-box">
              <b>扫描提示：</b>
              <ul><li v-for="(item, index) in scan.warnings" :key="index">{{ item }}</li></ul>
            </div>
            <div class="target-note">
              <strong>这是共享资源目录，不是当前实例私有目录。</strong><br />
              导入后会影响所有使用同一 <span class="mono">{{ scan.targetRoot }}</span> 的实例。已有有效文件默认跳过，校验失败文件默认不覆盖。
            </div>
            <div class="note"><b>扫描结果不是导入结果。</b>下一步可选择“仅补齐缺失”或“替换校验失败文件”；后者会备份原文件。</div>
          </template>
        </template>

        <!-- Step 3: policy -->
        <template v-else-if="step === 3">
          <div v-if="running.length" class="guard-card" role="alert">
            <div>
              <b>无法继续：有游戏正在运行</b>
              <p>检测到{{ runningLabel }}正在运行。导入会修改共享资源目录 <span class="mono">{{ targetRoot }}</span>。请先停止游戏，再点击「重新检测」。</p>
            </div>
            <div class="guard-actions">
              <button type="button" class="btn btn-sm" @click="stopAll">停止游戏</button>
              <button type="button" class="btn btn-sm" @click="recheck">重新检测</button>
            </div>
          </div>

          <div v-if="blocking === 'disk'" class="block-card" role="alert">
            <div class="block-title"><Icon name="disk" />磁盘空间不足，暂不能导入</div>
            <p>
              资源 {{ formatBytes(preflight?.resourceBytes || 0) }}，按 10% 余量需要 {{ formatBytes(preflight?.requiredBytes || 0) }}；当前可用 {{ formatBytes(preflight?.freeBytes || 0) }}，还差 {{ formatBytes(diskShortfall) }}。请清理磁盘后重新检测。
            </p>
            <div class="block-actions">
              <button type="button" class="btn btn-sm" @click="openDisk">打开磁盘管理</button>
              <button type="button" class="btn btn-sm" @click="recheck">重新检测</button>
            </div>
          </div>

          <div v-if="blocking === 'target'" class="block-card" role="alert">
            <div class="block-title"><Icon name="folder" />目标目录不可写</div>
            <p>{{ preflight?.detail || '无法写入共享资源目录，请检查目录权限后重新检测。' }}</p>
            <div class="block-actions"><button type="button" class="btn btn-sm" @click="recheck">重新检测</button></div>
          </div>

          <div v-if="preflightError" class="error-box" role="alert"><b>预检失败：</b>{{ preflightError }}</div>

          <h3 class="section-title">写入策略</h3>
          <p class="section-hint">默认只补齐缺失文件；已有有效文件不会被覆盖。</p>
          <div class="policy-list">
            <label class="policy" :class="{ 'is-active': policy === 'missing' }">
              <input v-model="policy" type="radio" name="import-policy" value="missing" />
              <div><b>仅补齐缺失文件 <span class="tag">推荐</span></b><small>跳过已有且校验通过的文件；校验失败的文件保持原样。</small></div>
            </label>
            <label class="policy" :class="{ 'is-active': policy === 'replace' }">
              <input v-model="policy" type="radio" name="import-policy" value="replace" />
              <div><b>补齐并替换校验失败文件</b><small>会先备份原文件；适合修复损坏的 libraries/assets。</small></div>
            </label>
          </div>
          <label class="check auto-verify">
            <input v-model="autoVerify" type="checkbox" :disabled="!instanceId" />
            导入完成后自动重新校验当前实例
            <span v-if="!instanceId" class="muted">（没有选中实例）</span>
          </label>

          <div class="policy-summary">
            <div><span>将写入</span><b>{{ writeCount.toLocaleString() }} 个文件 · 最多 {{ formatBytes(scan?.requiredBytes || 0) }}</b></div>
            <div><span>将跳过</span><b>{{ skipCount.toLocaleString() }} 个文件</b></div>
            <div><span>不会导入</span><b>存档、模组、设置、日志</b></div>
            <div>
              <span>目标空间</span>
              <b :class="preflight?.sufficient ? 'ok' : 'warn'">
                需要 {{ formatBytes(preflight?.requiredBytes || 0) }}（含余量）· 可用 {{ formatBytes(preflight?.freeBytes || 0) }}
              </b>
            </div>
          </div>

          <div class="note">
            <b>替换策略会先备份原文件。</b>如果导入中断，已替换文件保留在 staging 的 backup 目录；已补齐的缺失文件会保留。
          </div>
        </template>

        <!-- Step 4: progress / done -->
        <template v-else>
          <div v-if="importing" class="progress-big" aria-live="polite">
            <div class="progress-big-top">
              <b>{{ importPercent }}%</b>
              <span>{{ formatBytes(importBytesDone) }} / {{ formatBytes(importBytesTotal) }}</span>
            </div>
            <div class="bar" :class="{ 'is-indeterminate': importTotal === 0 }"><i :style="importTotal > 0 ? { width: importPercent + '%' } : undefined"></i></div>
            <div class="progress-stats">
              <div>已处理<b>{{ importDone.toLocaleString() }} / {{ importTotal.toLocaleString() }}</b></div>
              <div>当前<b class="mono">{{ importCurrent || importStage }}</b></div>
            </div>
            <div class="note"><b>取消后：</b>已提交的文件保留；未提交的临时文件会清理。不会删除已有资源。</div>
          </div>

          <template v-else-if="importCanceled || importError">
            <div class="done-hero">
              <div class="done-icon is-warn"><Icon name="warning" /></div>
              <h3>{{ importCanceled ? '已取消导入' : '导入未完成' }}</h3>
              <p>{{ importCanceled ? '已提交的文件保留，未提交文件未写入。' : importError }}</p>
            </div>
            <div v-if="importReport" class="done-grid">
              <div><small>已复制</small><b>{{ importReport.copied.toLocaleString() }}</b></div>
              <div><small>已跳过</small><b>{{ importReport.skipped.toLocaleString() }}</b></div>
              <div><small>已替换</small><b>{{ importReport.replaced.toLocaleString() }}</b></div>
              <div><small>仍缺失</small><b>{{ importReport.missing.toLocaleString() }}</b></div>
            </div>
            <div class="note">重新扫描会跳过已经有效的文件，只补齐剩余部分。</div>
          </template>

          <template v-else>
            <div class="done-hero">
              <div class="done-icon"><Icon name="check" /></div>
              <h3>导入完成</h3>
              <p>已写入共享资源目录{{ autoVerify && instanceId ? '，正在重新校验当前实例。' : '。' }}</p>
            </div>
            <div v-if="importReport" class="done-grid">
              <div><small>已复制</small><b>{{ importReport.copied.toLocaleString() }}</b></div>
              <div><small>已跳过</small><b>{{ importReport.skipped.toLocaleString() }}</b></div>
              <div><small>已替换</small><b>{{ importReport.replaced.toLocaleString() }}</b></div>
              <div><small>仍缺失</small><b>{{ importReport.missing.toLocaleString() }}</b></div>
            </div>
            <div v-if="verifyLoading" class="verify-line"><span class="spinner"></span>正在本地校验当前实例…</div>
            <div v-else-if="verifyError" class="warning-box"><b>导入已完成，但本地校验失败：</b>{{ verifyError }}</div>
            <div v-else-if="verifyCounts" class="verify-box" :class="verifyMissing ? 'is-warn' : 'is-ok'">
              <b>{{ verifyMissing ? '仍有 ' + verifyMissing.toLocaleString() + ' 个文件未通过校验' : '当前实例本地校验通过' }}</b>
              <span>有效 {{ verifyCounts.skipValid.toLocaleString() }} · 缺失 {{ verifyCounts.missing.toLocaleString() }} · 无效 {{ (verifyCounts.invalid + verifyCounts.skipInvalid).toLocaleString() }}</span>
            </div>
            <div v-if="importReport?.errors?.length" class="error-box">
              <b>报告中的错误：</b>
              <ul><li v-for="(item, index) in importReport.errors" :key="index">{{ item }}</li></ul>
            </div>
            <div v-if="importReport?.reportPath" class="report-line"><span>导入报告</span><b class="mono">{{ importReport.reportPath }}</b></div>
          </template>
        </template>
      </div>

      <footer class="modal-foot import-foot">
        <span v-if="notice" class="foot-notice">{{ notice }}</span>
        <span v-else class="foot-note">
          {{ step === 1 ? '扫描只读，不会修改现有资源' : step === 2 ? '扫描只读 · 可取消' : step === 3 ? '导入会写入共享资源目录' : importing ? '导入中 · 可取消，已提交文件保留' : '已提交文件保留' }}
        </span>

        <div class="foot-actions">
          <template v-if="step === 1">
            <button type="button" class="btn btn-ghost" @click="requestClose">取消</button>
            <span v-if="scanHint" id="scanBlockHint" class="foot-hint"><Icon name="warning" />{{ scanHint }}</span>
            <button type="button" class="btn btn-primary" :disabled="!!scanHint || scanning" :aria-describedby="scanHint ? 'scanBlockHint' : undefined" @click="startScan">开始扫描</button>
          </template>

          <template v-else-if="step === 2">
            <template v-if="scanning">
              <button type="button" class="btn" @click="cancelScan">取消扫描</button>
            </template>
            <template v-else>
              <button type="button" class="btn btn-ghost" @click="goBack">{{ scanError ? '重新选择' : '上一步' }}</button>
              <button type="button" class="btn btn-ghost" @click="requestClose">取消</button>
              <button v-if="!scanError" type="button" class="btn btn-primary" @click="goPolicy">继续</button>
            </template>
          </template>

          <template v-else-if="step === 3">
            <button type="button" class="btn btn-ghost" @click="goBack">上一步</button>
            <button type="button" class="btn btn-ghost" @click="requestClose">取消</button>
            <span v-if="startHint" id="startBlockHint" class="foot-hint is-danger"><Icon name="warning" />{{ startHint }}</span>
            <button type="button" class="btn btn-primary" :disabled="!!startHint || importing" :aria-describedby="startHint ? 'startBlockHint' : undefined" @click="startImport">开始导入</button>
          </template>

          <template v-else>
            <template v-if="importing">
              <button type="button" class="btn" @click="cancelImport">取消导入</button>
            </template>
            <template v-else>
              <button type="button" class="btn btn-ghost" @click="requestClose">关闭</button>
              <button type="button" class="btn btn-primary" @click="resetForRescan">重新扫描补齐</button>
            </template>
          </template>
        </div>
      </footer>
    </div>
  </div>
</template>

<style scoped>
.modal-import {
  width: min(860px, 100%);
  max-height: min(760px, calc(100% - 20px));
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.modal-head {
  padding: 16px 20px 12px;
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  border-bottom: 1px solid var(--line);
}

.modal-head h2 {
  margin: 0;
  font-size: 18px;
  letter-spacing: -0.02em;
}

.modal-head p {
  margin: 5px 0 0;
  color: var(--muted);
  font-size: 10.5px;
}

.stepper {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  padding: 12px 20px;
  border-bottom: 1px solid var(--line);
  background: var(--surface-2);
}

.step {
  display: flex;
  align-items: center;
  gap: 7px;
  color: var(--faint);
  font-size: 10px;
  min-width: 0;
}

.step:not(:last-child)::after {
  content: "";
  height: 1px;
  flex: 1;
  margin: 0 9px 0 2px;
  background: var(--line-strong);
}

.step-num {
  width: 20px;
  height: 20px;
  flex: none;
  display: grid;
  place-items: center;
  border: 1px solid var(--line-strong);
  border-radius: 50%;
  font-family: var(--mono);
  font-size: 9px;
}

.step.is-active {
  color: var(--text);
}

.step.is-active .step-num {
  border-color: var(--accent);
  color: var(--accent-ink);
  background: var(--accent);
}

.step.is-done {
  color: var(--accent);
}

.step.is-done .step-num {
  border-color: rgba(124, 196, 90, 0.4);
  color: var(--accent);
  background: rgba(124, 196, 90, 0.1);
}

.import-body {
  padding: 18px 20px;
  overflow: auto;
  min-height: 360px;
}

.section-title {
  margin: 0 0 4px;
  font-size: 12px;
  color: var(--text);
}

.section-hint {
  margin: 0 0 12px;
  color: var(--muted);
  font-size: 10.5px;
  line-height: 1.55;
}

.segmented {
  display: inline-flex;
  gap: 3px;
  padding: 3px;
  border: 1px solid var(--line);
  border-radius: 9px;
  background: var(--surface-2);
}

.segmented button {
  padding: 6px 10px;
  border-radius: 6px;
  color: var(--muted);
  font-size: 10.5px;
}

.segmented button.is-active {
  background: var(--surface-3);
  color: var(--text);
}

.segmented button:disabled {
  color: var(--faint);
}

.path-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 12px 0;
}

.path-box {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 10px;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: var(--surface-2);
  color: var(--muted);
}

.path-box code {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-2);
  font-size: 10.5px;
}

.scope {
  display: grid;
  gap: 10px;
  padding: 12px;
  border: 1px solid var(--line);
  border-radius: 9px;
  background: var(--surface-2);
}

.scope-row {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.scope-label {
  width: 62px;
  flex: none;
  color: var(--faint);
  font-size: 10px;
}

.chip-row {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.check {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--text-2);
  font-size: 10.5px;
  cursor: pointer;
}

.check input {
  width: 14px;
  height: 14px;
  accent-color: var(--accent);
}

.muted {
  color: var(--faint);
}

.note,
.target-note,
.warning-box,
.error-box {
  margin-top: 12px;
  padding: 9px 11px;
  border-radius: 8px;
  font-size: 10.5px;
  line-height: 1.6;
}

.note {
  border: 1px solid var(--line);
  background: var(--surface-2);
  color: var(--muted);
}

.target-note {
  border: 1px solid rgba(119, 174, 201, 0.25);
  background: rgba(119, 174, 201, 0.07);
  color: var(--text-2);
}

.warning-box {
  border: 1px solid rgba(216, 173, 90, 0.3);
  background: rgba(216, 173, 90, 0.07);
  color: var(--text-2);
}

.error-box {
  border: 1px solid rgba(216, 115, 103, 0.35);
  background: rgba(216, 115, 103, 0.07);
  color: var(--text-2);
}

.error-box ul,
.warning-box ul {
  margin: 6px 0 0;
  padding-left: 16px;
}

.guard-card {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  padding: 11px 12px;
  border: 1px solid rgba(216, 173, 90, 0.4);
  border-radius: 9px;
  background: rgba(216, 173, 90, 0.08);
}

.guard-card b {
  color: var(--gold);
  font-size: 11px;
}

.guard-card p {
  margin: 4px 0 0;
  color: var(--text-2);
  font-size: 10.5px;
  line-height: 1.6;
}

.guard-actions {
  display: flex;
  flex: none;
  gap: 6px;
}

.scan-progress {
  padding: 6px 0;
}

.scan-progress-top,
.progress-big-top {
  display: flex;
  justify-content: space-between;
  align-items: baseline;
  gap: 10px;
  color: var(--text-2);
  font-size: 11px;
}

.bar {
  height: 5px;
  margin: 9px 0;
  border-radius: 4px;
  background: var(--surface-3);
  overflow: hidden;
}

.bar i {
  display: block;
  height: 100%;
  border-radius: inherit;
  background: linear-gradient(90deg, var(--accent), var(--accent-2));
  transition: width 0.2s ease;
}

.bar.is-indeterminate i {
  width: 38%;
  animation: import-slide 1.1s ease-in-out infinite;
}

@keyframes import-slide {
  0% { transform: translateX(-110%); }
  100% { transform: translateX(280%); }
}

.scan-current {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--faint);
  font-size: 9.5px;
}

.report-grid {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 7px;
}

.report-cell {
  padding: 9px 10px;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: var(--surface-2);
}

.report-cell small {
  display: block;
  color: var(--faint);
  font-size: 9.5px;
}

.report-cell b {
  display: block;
  margin-top: 4px;
  font-family: var(--mono);
  font-size: 17px;
  font-weight: 600;
}

.report-cell.is-ok b { color: var(--accent); }
.report-cell.is-warn b { color: var(--gold); }
.report-cell.is-bad b { color: var(--danger); }

.report-line {
  display: flex;
  justify-content: space-between;
  gap: 12px;
  padding: 6px 0;
  border-bottom: 1px solid var(--line);
  color: var(--muted);
  font-size: 10.5px;
}

.report-line > span {
  flex: none;
  white-space: nowrap;
}

.report-line b {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-2);
  font-weight: 500;
}

.policy-list {
  display: grid;
  gap: 8px;
}

.policy {
  display: flex;
  align-items: flex-start;
  gap: 9px;
  padding: 10px 11px;
  border: 1px solid var(--line);
  border-radius: 9px;
  background: var(--surface-2);
  cursor: pointer;
}

.policy.is-active {
  border-color: var(--accent);
  background: rgba(124, 196, 90, 0.06);
}

.policy input {
  margin-top: 2px;
  accent-color: var(--accent);
}

.policy b {
  display: block;
  color: var(--text);
  font-size: 11px;
}

.policy small {
  display: block;
  margin-top: 3px;
  color: var(--muted);
  font-size: 10px;
  line-height: 1.5;
}

.tag {
  padding: 1px 5px;
  border-radius: 4px;
  background: rgba(124, 196, 90, 0.14);
  color: var(--accent);
  font-size: 8.5px;
}

.auto-verify {
  margin-top: 12px;
}

.policy-summary {
  display: grid;
  gap: 6px;
  margin-top: 12px;
  padding: 11px;
  border: 1px solid var(--line);
  border-radius: 9px;
  background: var(--surface-2);
}

.policy-summary > div {
  display: flex;
  justify-content: space-between;
  gap: 12px;
  font-size: 10.5px;
}

.policy-summary span { color: var(--faint); }
.policy-summary b { color: var(--text-2); font-weight: 500; text-align: right; }
.policy-summary b.ok { color: var(--accent); }
.policy-summary b.warn { color: var(--danger); }

.block-card {
  margin-bottom: 12px;
  padding: 11px 12px;
  border: 1px solid rgba(216, 115, 103, 0.4);
  border-radius: 9px;
  background: rgba(216, 115, 103, 0.07);
}

.block-title {
  display: flex;
  align-items: center;
  gap: 6px;
  color: var(--danger);
  font-size: 11px;
  font-weight: 600;
}

.block-card p {
  margin: 6px 0 0;
  color: var(--text-2);
  font-size: 10.5px;
  line-height: 1.6;
}

.block-actions {
  margin-top: 8px;
}

.progress-big {
  padding: 8px 0;
}

.progress-big-top b {
  color: var(--text);
  font-family: var(--mono);
  font-size: 28px;
  font-weight: 600;
}

.progress-big-top span {
  color: var(--muted);
  font-size: 10.5px;
}

.progress-stats {
  display: grid;
  grid-template-columns: 1fr 1.5fr;
  gap: 8px;
  margin-top: 10px;
}

.progress-stats div {
  display: grid;
  gap: 4px;
  padding: 8px 10px;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: var(--surface-2);
  color: var(--faint);
  font-size: 9.5px;
}

.progress-stats b {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-2);
  font-size: 11px;
  font-weight: 500;
}

.done-hero {
  padding: 6px 0 14px;
  text-align: center;
}

.done-icon {
  width: 44px;
  height: 44px;
  margin: 0 auto 8px;
  display: grid;
  place-items: center;
  border-radius: 50%;
  background: rgba(124, 196, 90, 0.12);
  color: var(--accent);
}

.done-icon.is-warn {
  background: rgba(216, 173, 90, 0.12);
  color: var(--gold);
}

.done-hero h3 {
  margin: 0;
  font-size: 16px;
}

.done-hero p {
  margin: 5px 0 0;
  color: var(--muted);
  font-size: 10.5px;
  line-height: 1.55;
}

.done-grid {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 7px;
}

.done-grid > div {
  padding: 9px 10px;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: var(--surface-2);
}

.done-grid small {
  display: block;
  color: var(--faint);
  font-size: 9.5px;
}

.done-grid b {
  display: block;
  margin-top: 3px;
  font-family: var(--mono);
  font-size: 16px;
}

.verify-line {
  display: flex;
  align-items: center;
  gap: 7px;
  margin-top: 12px;
  color: var(--muted);
  font-size: 10.5px;
}

.spinner {
  width: 11px;
  height: 11px;
  border: 2px solid var(--line-strong);
  border-top-color: var(--accent);
  border-radius: 50%;
  animation: import-spin 0.8s linear infinite;
}

@keyframes import-spin {
  to { transform: rotate(360deg); }
}

.verify-box {
  display: grid;
  gap: 4px;
  margin-top: 12px;
  padding: 9px 11px;
  border-radius: 8px;
  font-size: 10.5px;
}

.verify-box.is-ok {
  border: 1px solid rgba(124, 196, 90, 0.3);
  background: rgba(124, 196, 90, 0.07);
  color: var(--text-2);
}

.verify-box.is-warn {
  border: 1px solid rgba(216, 173, 90, 0.3);
  background: rgba(216, 173, 90, 0.07);
  color: var(--text-2);
}

.verify-box span { color: var(--muted); }

.import-foot {
  padding: 12px 20px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  border-top: 1px solid var(--line);
  background: var(--surface-2);
}

.foot-note,
.foot-notice {
  color: var(--faint);
  font-size: 9.5px;
}

.foot-notice { color: var(--gold); }

.foot-actions {
  display: flex;
  align-items: center;
  gap: 7px;
  margin-left: auto;
}

.foot-hint {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  color: var(--gold);
  font-size: 10px;
}

.foot-hint.is-danger { color: var(--danger); }

@media (max-width: 760px) {
  .modal-import { max-height: calc(100% - 12px); }
  .stepper { padding: 10px 12px; gap: 2px; }
  .step { font-size: 9px; gap: 4px; white-space: nowrap; }
  .step:not(:last-child)::after { display: none; }
  .import-body { padding: 14px 12px; }
  .modal-head { padding: 14px 12px 10px; }
  .import-foot { padding: 10px 12px; flex-wrap: wrap; }
  .foot-actions { width: 100%; flex-wrap: wrap; justify-content: flex-end; }
  .foot-hint { flex-basis: 100%; justify-content: flex-end; order: -1; }
  .report-grid { grid-template-columns: repeat(3, minmax(0, 1fr)); }
  .done-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .guard-card { flex-direction: column; }
  .scope-row { align-items: flex-start; flex-direction: column; gap: 6px; }
  .scope-label { width: auto; }
}
</style>
