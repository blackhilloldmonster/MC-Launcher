<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import * as Launcher from '../../bindings/mc-launcher/uiapp/wails/launcherservice'
import ControllerSettings from './ControllerSettings.vue'
import type { GameSettings, SkinPreset } from '../../bindings/mc-launcher/uiapp/wails/models'

const props = defineProps<{ instanceId: string; version: string; name: string }>()
const emit = defineEmits<{ close: []; saved: [] }>()

const tab = ref<'game' | 'keys' | 'identity' | 'controller'>('identity')
const loading = ref(true)
const saving = ref(false)
const error = ref('')
const exists = ref(false)
const path = ref('')
const keybindings = ref<{ key: string; value: string }[]>([])
const playerName = ref('')
const skinModel = ref<'classic' | 'slim'>('classic')
const skinPath = ref('')
const customPreview = ref<{ previewUrl?: string } | null>(null)
const skinInfo = ref<{ enabled: boolean; model: string; character?: string; outfit?: string; preset?: string; packPath: string; previewUrl?: string } | null>(null)
const skinPresets = ref<SkinPreset[]>([])
const selectedCharacter = ref<'steve' | 'alex'>('steve')
const selectedOutfit = ref<'default' | 'zombie' | 'boxer' | 'custom'>('default')
const selectedPreset = computed(() => skinPresets.value.find((item) => item.character === selectedCharacter.value && item.outfit === selectedOutfit.value) || null)
const visiblePresets = computed(() => skinPresets.value.filter((item) => item.character === selectedCharacter.value))
const outfitLabels: Record<string, string> = { default: '默认', zombie: '僵尸', boxer: '拳击手' }

const form = reactive<Record<string, string>>({
  renderDistance: '12',
  guiScale: '2',
  fov: '70',
  gamma: '0.5',
  particles: 'all',
  graphics: 'fancy',
  maxFps: '120',
  lang: 'zh_cn',
  mouseSensitivity: '0.5',
  soundCategory_master: '1.0',
})

const gameFields = [
  { key: 'renderDistance', label: '渲染距离', type: 'number', min: 2, max: 32, step: 1 },
  { key: 'guiScale', label: '界面缩放', type: 'select', options: [['0', '自动'], ['1', '小'], ['2', '中'], ['3', '大'], ['4', '超大']] },
  { key: 'fov', label: '视野 FOV', type: 'number', min: 30, max: 110, step: 1 },
  { key: 'gamma', label: '亮度 Gamma', type: 'number', min: 0, max: 1, step: 0.1 },
  { key: 'particles', label: '粒子效果', type: 'select', options: [['minimal', '最少'], ['decreased', '减少'], ['all', '全部']] },
  { key: 'graphics', label: '画质', type: 'select', options: [['fast', '流畅'], ['fancy', '精细'], ['fabulous', '极佳']] },
  { key: 'maxFps', label: '最大帧率', type: 'number', min: 10, max: 260, step: 10 },
  { key: 'lang', label: '游戏语言', type: 'select', options: [['zh_cn', '简体中文'], ['zh_tw', '繁體中文'], ['en_us', 'English'], ['ja_jp', '日本語']] },
  { key: 'mouseSensitivity', label: '鼠标灵敏度', type: 'number', min: 0, max: 1, step: 0.05 },
  { key: 'soundCategory_master', label: '主音量', type: 'number', min: 0, max: 1, step: 0.1 },
]

const keyLabels: Record<string, string> = {
  'key_key.attack': '攻击 / 破坏',
  'key_key.use': '使用 / 放置',
  'key_key.forward': '前进',
  'key_key.back': '后退',
  'key_key.left': '左移',
  'key_key.right': '右移',
  'key_key.jump': '跳跃',
  'key_key.sneak': '潜行',
  'key_key.sprint': '疾跑',
  'key_key.inventory': '物品栏',
  'key_key.drop': '丢弃物品',
  'key_key.pickItem': '选取方块',
  'key_key.chat': '聊天',
  'key_key.playerlist': '玩家列表',
  'key_key.command': '命令',
  'key_key.hotbar.1': '快捷栏 1',
  'key_key.hotbar.2': '快捷栏 2',
  'key_key.hotbar.3': '快捷栏 3',
  'key_key.hotbar.4': '快捷栏 4',
  'key_key.hotbar.5': '快捷栏 5',
  'key_key.hotbar.6': '快捷栏 6',
  'key_key.hotbar.7': '快捷栏 7',
  'key_key.hotbar.8': '快捷栏 8',
  'key_key.hotbar.9': '快捷栏 9',
}

function readError(err: unknown): string {
  return err instanceof Error ? err.message : String(err)
}

function applySettings(settings: GameSettings) {
  exists.value = settings.exists
  path.value = settings.path
  keybindings.value = (settings.keybindings || []).map((item) => ({ key: item.key, value: item.value }))
  for (const field of gameFields) {
    const value = settings.values?.[field.key]
    if (value !== undefined) form[field.key] = value
  }
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    applySettings(await Launcher.InstanceGameSettings(props.instanceId))
    const list = await Launcher.ListInstances()
    const current = (list || []).find((item) => item.id === props.instanceId)
    playerName.value = current?.playerName || ''
    const [skin, presets] = await Promise.all([Launcher.InstanceSkin(props.instanceId), Launcher.SkinPresets()])
    skinInfo.value = skin
    skinPresets.value = presets || []
    const preset = skin.preset || ''
    const [character, outfit] = preset.split('-')
    selectedCharacter.value = character === 'alex' ? 'alex' : 'steve'
    selectedOutfit.value = ['default', 'zombie', 'boxer'].includes(outfit) ? outfit as 'default' | 'zombie' | 'boxer' : 'custom'
    skinModel.value = skin.model === 'slim' ? 'slim' : 'classic'
  } catch (err) {
    error.value = readError(err)
  } finally {
    loading.value = false
  }
}

async function previewSelectedSkin() {
  if (!skinPath.value) return
  try {
    customPreview.value = await Launcher.PreviewSkinFile(skinPath.value, skinModel.value)
  } catch (err) {
    error.value = readError(err)
  }
}

async function chooseSkin() {
  try {
    const selected = await Launcher.ChooseSkinFile()
    if (selected) {
      skinPath.value = selected
      customPreview.value = await Launcher.PreviewSkinFile(selected, skinModel.value)
    }
  } catch (err) {
    error.value = readError(err)
  }
}

function selectCharacter(character: 'steve' | 'alex') {
  selectedCharacter.value = character
  if (selectedOutfit.value === 'custom') skinModel.value = character === 'alex' ? 'slim' : 'classic'
}

function selectOutfit(outfit: 'default' | 'zombie' | 'boxer' | 'custom') {
  selectedOutfit.value = outfit
}

async function applyPreset() {
  if (!selectedPreset.value) return
  saving.value = true
  error.value = ''
  try {
    skinInfo.value = await Launcher.ApplyInstanceSkinPreset(props.instanceId, selectedPreset.value.id)
    emit('saved')
  } catch (err) {
    error.value = readError(err)
  } finally {
    saving.value = false
  }
}

async function applySkin() {
  if (!skinPath.value) {
    error.value = '请先选择 PNG 皮肤文件'
    return
  }
  saving.value = true
  error.value = ''
  try {
    skinInfo.value = await Launcher.SetInstanceSkin(props.instanceId, skinPath.value, skinModel.value)
    customPreview.value = skinInfo.value
    skinPath.value = ''
    emit('saved')
  } catch (err) {
    error.value = readError(err)
  } finally {
    saving.value = false
  }
}

async function saveIdentity() {
  saving.value = true
  error.value = ''
  try {
    await Launcher.SaveInstancePlayerName(props.instanceId, playerName.value)
    if (selectedOutfit.value !== 'custom' && selectedPreset.value) {
      skinInfo.value = await Launcher.ApplyInstanceSkinPreset(props.instanceId, selectedPreset.value.id)
    } else if (skinPath.value) {
      skinInfo.value = await Launcher.SetInstanceSkin(props.instanceId, skinPath.value, skinModel.value)
    }
    skinPath.value = ''
    emit('saved')
    emit('close')
  } catch (err) {
    error.value = readError(err)
  } finally {
    saving.value = false
  }
}

async function save() {
  saving.value = true
  error.value = ''
  const values: Record<string, string> = {}
  for (const field of gameFields) values[field.key] = form[field.key]
  for (const binding of keybindings.value) {
    if (binding.key.trim()) values[binding.key.trim()] = binding.value
  }
  try {
    applySettings(await Launcher.SaveInstanceGameSettings(props.instanceId, values))
    emit('saved')
    emit('close')
  } catch (err) {
    error.value = readError(err)
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="modal-backdrop" @click.self="emit('close')">
    <div class="modal modal-instance-settings" role="dialog" aria-modal="true" aria-labelledby="instance-settings-title">
      <header class="modal-head">
        <div>
          <h2 id="instance-settings-title">实例设置 · {{ name }}</h2>
          <p>版本 {{ version }} · 仅影响当前实例，游戏运行时不可保存</p>
        </div>
        <button type="button" class="icon-btn" aria-label="关闭" @click="emit('close')">✕</button>
      </header>

      <div class="settings-tabs" role="tablist">
        <button type="button" :class="{ 'is-active': tab === 'identity' }" @click="tab = 'identity'">角色与外观</button>
        <button type="button" :class="{ 'is-active': tab === 'game' }" @click="tab = 'game'">显示效果</button>
        <button type="button" :class="{ 'is-active': tab === 'keys' }" @click="tab = 'keys'">键盘键位</button>
        <button type="button" :class="{ 'is-active': tab === 'controller' }" @click="tab = 'controller'">手柄与 Mod</button>
      </div>

      <div class="settings-body">
        <div v-if="error" class="error-box" role="alert">{{ error }}</div>
        <div v-if="loading" class="empty">正在读取 options.txt…</div>

        <template v-else-if="tab === 'game'">
          <div class="path-line">
            <span class="mono">{{ path }}</span>
            <span class="tag">{{ exists ? '已有配置' : '首次保存时创建' }}</span>
          </div>
          <div class="setting-grid">
            <label v-for="field in gameFields" :key="field.key" class="setting">
              <span>{{ field.label }}</span>
              <select v-if="field.type === 'select'" v-model="form[field.key]">
                <option v-for="option in field.options" :key="option[0]" :value="option[0]">{{ option[1] }}</option>
              </select>
              <input
                v-else
                v-model="form[field.key]"
                type="number"
                :min="field.min"
                :max="field.max"
                :step="field.step"
              />
            </label>
          </div>
          <div class="note">保存会写入当前实例的 <span class="mono">game/options.txt</span>，并保留一份 <span class="mono">options.txt.bak</span>。难度、游戏模式属于世界存档，不在此处修改。</div>
        </template>

        <template v-else-if="tab === 'keys'">
          <div class="keybind-head">
            <span>按键</span>
            <span>绑定值（例如 <span class="mono">key.mouse.left</span>、<span class="mono">key.keyboard.space</span>）</span>
          </div>
          <div class="keybind-list">
            <label v-for="binding in keybindings" :key="binding.key" class="keybind-row">
              <span>{{ keyLabels[binding.key] || binding.key }}</span>
              <code>{{ binding.key }}</code>
              <input v-model="binding.value" spellcheck="false" />
            </label>
          </div>
          <div v-if="keybindings.length === 0" class="empty">这个实例还没有键盘键位配置。启动一次游戏或保存后会自动生成。</div>
          <div class="note">键位值遵循 Minecraft <span class="mono">options.txt</span> 格式。保存前请确认没有重复绑定；手柄绑定不在本页。</div>
        </template>

        <template v-else-if="tab === 'controller'">
          <ControllerSettings :instance-id="instanceId" @saved="emit('saved')" />
        </template>

        <template v-else>
          <div class="identity-grid">
            <label class="setting">
              <span>实例玩家名</span>
              <input v-model="playerName" maxlength="16" placeholder="留空则使用全局玩家名" />
              <small>离线 UUID 按此名称生成；留空回退到设置中的全局玩家名。</small>
            </label>
            <div class="character-block">
              <span>角色</span>
              <div class="segmented">
                <button type="button" :class="{ 'is-active': selectedCharacter === 'steve' }" @click="selectCharacter('steve')">史蒂夫</button>
                <button type="button" :class="{ 'is-active': selectedCharacter === 'alex' }" @click="selectCharacter('alex')">阿历克斯</button>
              </div>
            </div>
          </div>

          <div class="outfit-head">
            <span>妆扮</span>
            <small>固定角色 + 妆扮预设；也可以导入自定义 PNG</small>
          </div>
          <div class="outfit-grid">
            <button
              v-for="preset in visiblePresets"
              :key="preset.id"
              type="button"
              class="outfit-card"
              :class="{ 'is-active': selectedOutfit === preset.outfit }"
              @click="selectOutfit(preset.outfit as 'default' | 'zombie' | 'boxer')"
            >
              <img :src="preset.previewUrl" :alt="preset.label" />
              <span>{{ outfitLabels[preset.outfit] || preset.outfit }}</span>
            </button>
            <button type="button" class="outfit-card custom" :class="{ 'is-active': selectedOutfit === 'custom' }" @click="selectOutfit('custom')">
              <span class="custom-icon">＋</span>
              <span>自定义</span>
            </button>
          </div>

          <div class="skin-row">
            <div class="skin-preview" :class="{ 'is-empty': !(selectedOutfit === 'custom' ? (customPreview?.previewUrl || skinInfo?.previewUrl) : selectedPreset?.previewUrl) }">
              <img v-if="selectedOutfit !== 'custom' && selectedPreset" :src="selectedPreset.previewUrl" :alt="selectedPreset.label" />
              <img v-else-if="customPreview?.previewUrl || skinInfo?.previewUrl" :src="customPreview?.previewUrl || skinInfo?.previewUrl" alt="当前实例皮肤预览" />
              <span v-else>暂无实例皮肤</span>
            </div>
            <div class="skin-actions">
              <b>{{ skinInfo?.enabled ? (selectedOutfit === 'custom' ? '当前为自定义皮肤' : '当前角色妆扮已启用') : '尚未导入实例皮肤' }}</b>
              <small v-if="selectedOutfit !== 'custom'">选择史蒂夫或阿历克斯的预设妆扮，点击“应用此角色”。</small>
              <small v-else>PNG 需为 64×64 或 64×32。资源包会覆盖该实例的默认 Steve/Alex 外观，不是 Mojang 账号皮肤。</small>
              <label v-if="selectedOutfit === 'custom'" class="setting compact">
                <span>自定义模型</span>
                <select v-model="skinModel" @change="previewSelectedSkin">
                  <option value="classic">经典 4px 手臂</option>
                  <option value="slim">纤细 3px 手臂</option>
                </select>
              </label>
              <div class="actions">
                <button v-if="selectedOutfit !== 'custom'" type="button" class="btn btn-sm btn-primary" :disabled="saving || !selectedPreset" @click="applyPreset">应用此角色</button>
                <template v-else>
                  <button type="button" class="btn btn-sm" :disabled="saving" @click="chooseSkin">选择 PNG…</button>
                  <button type="button" class="btn btn-sm btn-primary" :disabled="saving || !skinPath" @click="applySkin">应用自定义皮肤</button>
                </template>
              </div>
              <small v-if="skinPath" class="mono path-hint">{{ skinPath }}</small>
            </div>
          </div>
          <div class="note">保存玩家名会更新启动参数；皮肤通过实例级资源包生效。多人服务器仍以服务器/账号皮肤为准。</div>
        </template>
      </div>

      <footer class="modal-foot">
        <span class="foot-note">游戏运行时禁止写入</span>
        <div class="actions">
          <button type="button" class="btn" @click="emit('close')">取消</button>
          <button v-if="tab === 'controller'" type="button" class="btn" @click="emit('close')">关闭</button>
          <button v-else-if="tab === 'identity'" type="button" class="btn btn-primary" :disabled="saving || loading" @click="saveIdentity">{{ saving ? '保存中…' : '保存角色设置' }}</button>
          <button v-else type="button" class="btn btn-primary" :disabled="saving || loading" @click="save">{{ saving ? '保存中…' : '保存设置' }}</button>
        </div>
      </footer>
    </div>
  </div>
</template>

<style scoped>
.modal-instance-settings { width: min(780px, 100%); max-height: min(760px, calc(100% - 20px)); display: flex; flex-direction: column; overflow: hidden; }
.modal-head { padding: 16px 20px 12px; display: flex; justify-content: space-between; align-items: flex-start; gap: 12px; border-bottom: 1px solid var(--line); }
.modal-head h2 { margin: 0; font-size: 18px; }
.modal-head p { margin: 5px 0 0; color: var(--muted); font-size: 10.5px; }
.settings-tabs { display: flex; gap: 4px; padding: 10px 20px 0; border-bottom: 1px solid var(--line); background: var(--surface-2); }
.settings-tabs button { padding: 7px 12px; border-radius: 7px 7px 0 0; color: var(--muted); font-size: 11px; }
.settings-tabs button.is-active { color: var(--text); background: var(--surface); border: 1px solid var(--line); border-bottom-color: var(--surface); }
.settings-body { padding: 16px 20px; overflow: auto; min-height: 360px; }
.path-line { display: flex; align-items: center; gap: 8px; margin-bottom: 12px; color: var(--muted); font-size: 9.5px; }
.path-line .mono { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tag { flex: none; padding: 2px 6px; border-radius: 4px; background: var(--surface-3); color: var(--text-2); font-size: 9px; }
.setting-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px 14px; }
.setting { display: grid; gap: 5px; color: var(--text-2); font-size: 10.5px; }
.setting select, .setting input, .keybind-row input { width: 100%; padding: 7px 9px; border: 1px solid var(--line); border-radius: 7px; background: var(--surface-2); color: var(--text); font: inherit; }
.keybind-head { display: grid; grid-template-columns: 150px 1fr 1fr; gap: 10px; padding: 0 2px 7px; color: var(--faint); font-size: 9.5px; border-bottom: 1px solid var(--line); }
.keybind-list { display: grid; gap: 6px; margin-top: 8px; }
.keybind-row { display: grid; grid-template-columns: 150px 1fr 1fr; align-items: center; gap: 10px; padding: 6px 2px; border-bottom: 1px solid var(--line); color: var(--text-2); font-size: 10.5px; }
.keybind-row code { color: var(--faint); font-size: 9px; overflow: hidden; text-overflow: ellipsis; }
.note { margin-top: 14px; padding: 9px 11px; border: 1px solid var(--line); border-radius: 8px; background: var(--surface-2); color: var(--muted); font-size: 10.5px; line-height: 1.6; }
.error-box { margin-bottom: 10px; padding: 9px 11px; border: 1px solid rgba(216,115,103,.35); border-radius: 8px; background: rgba(216,115,103,.07); color: var(--text-2); font-size: 10.5px; }
.empty { padding: 40px 0; color: var(--muted); text-align: center; font-size: 11px; }
.modal-foot { padding: 12px 20px; display: flex; justify-content: space-between; align-items: center; gap: 10px; border-top: 1px solid var(--line); background: var(--surface-2); }
.foot-note { color: var(--faint); font-size: 9.5px; }
.actions { display: flex; gap: 7px; margin-left: auto; }
.identity-grid { display: grid; grid-template-columns: 1.2fr .8fr; gap: 14px; }
.character-block { display: grid; gap: 5px; color: var(--text-2); font-size: 10.5px; }
.segmented { display: inline-flex; gap: 3px; padding: 3px; border: 1px solid var(--line); border-radius: 8px; background: var(--surface-2); }
.segmented button { padding: 7px 12px; border-radius: 6px; color: var(--muted); font-size: 10.5px; }
.segmented button.is-active { background: var(--surface-3); color: var(--text); }
.outfit-head { display: flex; align-items: baseline; gap: 8px; margin: 16px 0 8px; color: var(--text-2); font-size: 10.5px; }
.outfit-head small { color: var(--faint); font-size: 9.5px; }
.outfit-grid { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px; }
.outfit-card { display: grid; place-items: center; gap: 5px; padding: 8px; border: 1px solid var(--line); border-radius: 8px; background: var(--surface-2); color: var(--muted); font-size: 9.5px; }
.outfit-card img { width: 72px; height: 108px; object-fit: contain; image-rendering: pixelated; }
.outfit-card.is-active { border-color: var(--accent); background: rgba(124,196,90,.06); color: var(--text); }
.outfit-card.custom .custom-icon { display: grid; place-items: center; width: 72px; height: 108px; border: 1px dashed var(--line-strong); border-radius: 6px; color: var(--faint); font-size: 24px; }
.skin-row { display: grid; grid-template-columns: 160px 1fr; gap: 14px; margin-top: 16px; padding: 12px; border: 1px solid var(--line); border-radius: 10px; background: var(--surface-2); }
.skin-preview { width: 160px; height: 240px; display: grid; place-items: center; overflow: hidden; border: 1px solid var(--line); border-radius: 8px; background: var(--surface); color: var(--faint); font-size: 9.5px; }
.skin-preview img { width: 100%; height: 100%; object-fit: contain; image-rendering: pixelated; }
.skin-actions { display: grid; align-content: start; gap: 8px; color: var(--muted); font-size: 10.5px; }
.skin-actions b { color: var(--text); font-size: 11px; }
.skin-actions small { line-height: 1.55; }
.skin-actions .actions { margin: 2px 0; }
.setting.compact { margin-top: 2px; }
.setting.compact select { padding: 6px 8px; }
.path-hint { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--faint); }
@media (max-width: 760px) { .outfit-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } .setting-grid, .keybind-head, .keybind-row { grid-template-columns: 1fr; } .keybind-head span:not(:first-child) { display: none; } .keybind-row code { display: none; } .settings-body { padding: 14px 12px; } .modal-head, .modal-foot { padding-left: 12px; padding-right: 12px; } }
</style>
