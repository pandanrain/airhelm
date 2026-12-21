import { ref } from 'vue'

export type AirhelmLocale = 'zh' | 'en'

const LOCALE_STORAGE_KEY = 'airhelm_locale'

function detectInitialLocale(): AirhelmLocale {
  try {
    const saved = typeof localStorage !== 'undefined' ? localStorage.getItem(LOCALE_STORAGE_KEY) : null
    if (saved === 'zh' || saved === 'en') return saved
  } catch {
    // ignore storage access failures in restricted environments
  }
  try {
    const lang = (typeof navigator !== 'undefined' && (navigator.language || (navigator as any).userLanguage)) || ''
    if (String(lang).toLowerCase().startsWith('zh')) return 'zh'
  } catch {
    // ignore
  }
  return 'en'
}

export const locale = ref<AirhelmLocale>(detectInitialLocale())

export function setLocale(next: AirhelmLocale): void {
  locale.value = next
  try {
    if (typeof localStorage !== 'undefined') {
      localStorage.setItem(LOCALE_STORAGE_KEY, next)
    }
  } catch {
    // ignore
  }
}

export function toggleLocale(): void {
  setLocale(locale.value === 'zh' ? 'en' : 'zh')
}

const MESSAGES: Record<AirhelmLocale, Record<string, string>> = {
  zh: {
    'nav.rooms': 'Agent 群聊',
    'nav.settings': '设置',
    'settings.theme': '外观主题',
    'settings.themeDark': '深色',
    'settings.themeLight': '浅色',
    'settings.language': '界面语言',
    'settings.langValue': '中文',
    'settings.deviceConfig': '设备配置',
    'settings.deviceConfigMeta': '目录与配额',
    'env.unset': 'Env',
    'env.defaultLabel': 'Default',
    'env.defaultDesc': '不指定环境',
    'env.nonProdLabel': 'Non-Prod',
    'env.nonProdDesc': '限制生产读取',
    'env.prodReadLabel': 'Prod Read',
    'env.prodReadDesc': '允许只读生产数据',
    'env.ariaSet': '设置环境作用域',
    'env.ariaCurrent': '环境作用域（当前：{label}）',
    'env.clear': '清除环境作用域',
    'composer.selectRepo': '选择项目',
    'composer.clearRepo': '取消选择项目',
    'composer.workOn': '在 {repo} 中开始...',
    'composer.ask': '向 {platform} 提问...',
    'section.pinned': '置顶',
    'section.projects': '项目',
    'section.recents': '最近',
    'section.createProject': '创建或添加本地项目',
    'section.noSessions': '暂无会话 — 点击 ✎ 开始',
    'section.more': '展开更多 ({count})',
    'section.collapse': '收起',
    'common.offline': '离线',
    'common.currentDevice': '当前设备',
    'browser.up': '上级',
    'browser.upAria': '上一级目录',
    'browser.home': '主目录',
    'browser.workspace': '工作区',
    'browser.loading': '正在读取目录...',
    'browser.empty': '当前目录下没有子文件夹',
    'browser.select': '选择',
    'browser.useCurrent': '设为当前目录',
    'browser.selectCurrent': '选择当前目录',
    'browser.loadFailedFallback': '读取目录失败，可直接手动输入路径',
    'config.title': '设备配置',
    'config.loading': '正在读取设备配置...',
    'config.loadError': '读取设备配置失败',
    'config.saveError': '保存配置失败',
    'config.workspaceRoot': '工作区扫描根目录 (workspace_root)',
    'config.workspacePlaceholder': '例如 ~/www/workspace 或 /Users/you/workspace',
    'config.workspaceHint': '用于自动发现本地 Git 项目及新建项目的默认位置。',
    'config.browse': '浏览目录',
    'config.collapseBrowser': '收起目录',
    'config.defaultEngine': '默认引擎',
    'config.approvalMode': '默认审批模式',
    'config.approvalAuto': 'Auto（自动执行）',
    'config.approvalAsk': 'Ask（写入前审批）',
    'config.approvalReadOnly': 'Read-only（只读分析）',
    'config.timeout': '无头超时 (秒)',
    'config.maxSlots': '最大并发槽位',
    'config.maxWorktrees': '最大 Worktree 数',
    'config.worktreeTtl': 'Worktree 回收 (小时)',
    'config.webhooks': '任务通知 Webhook',
    'config.webhooksHint': '支持飞书 / Slack / Discord / 通用 Webhook，留空密钥保持原值。',
    'config.addWebhook': '+ 添加 Webhook',
    'config.webhookNamePlaceholder': '名称（可选，如 飞书群）',
    'config.webhookTypeAuto': '自动识别',
    'config.webhookTypeFeishu': '飞书',
    'config.webhookTypeGeneric': '通用 Webhook',
    'config.webhookEnabled': '启用',
    'config.webhookRemoveAria': '删除 Webhook',
    'config.webhookSecretConfigured': '已配置密钥（留空保持不变）',
    'config.webhookSecretPlaceholder': '签名密钥 Secret（可选）',
    'config.webhookEventCompleted': '完成',
    'config.webhookEventFailed': '失败',
    'config.webhookEventApproval': '待审批',
    'config.save': '保存配置',
    'config.saving': '保存中...',
    'config.cancel': '取消',
    'config.savedToast': '设备配置已保存并生效',
    'project.title': '创建或添加项目',
    'project.namePlaceholder': '项目名称',
    'project.sourceFolders': '本地目录',
    'project.addFolderOn': '添加目录到',
    'project.addBtn': '添加',
    'project.browseOnDevice': '选择 {device} 上的目录',
    'project.folderOn': '设备目录：{device}',
    'project.browseDir': '浏览目录',
    'project.manualPath': '手动输入',
    'project.change': '更改',
    'project.confirm': '确认',
    'project.cancel': '取消',
    'project.create': '创建项目',
    'project.creating': '创建中...',
    'project.pathHint': '已有本地目录将直接绑定；不存在的目录会自动创建并初始化 Git（main 分支）。',
    'project.defaultHint': '不添加路径时，将在 {device} 的默认工作区 (workspace_root) 下新建并初始化项目。',
    'project.browseFailed': '无法读取设备目录',
    'project.browseSwitchedManual': '{msg}，已切换为手动输入路径。',
    'project.invalidName': '项目名称仅支持字母、数字、下划线、点与中划线',
    'project.invalidPath': '项目路径格式不合法',
    'project.createFailed': '创建项目失败',
  },
  en: {
    'nav.rooms': 'Agent Rooms',
    'nav.settings': 'Settings',
    'settings.theme': 'Appearance',
    'settings.themeDark': 'Dark',
    'settings.themeLight': 'Light',
    'settings.language': 'Language',
    'settings.langValue': 'English',
    'settings.deviceConfig': 'Device Config',
    'settings.deviceConfigMeta': 'Dirs & Quotas',
    'env.unset': 'Env',
    'env.defaultLabel': 'Default',
    'env.defaultDesc': 'No env scope',
    'env.nonProdLabel': 'Non-Prod',
    'env.nonProdDesc': 'Block prod reads',
    'env.prodReadLabel': 'Prod Read',
    'env.prodReadDesc': 'Allow prod read-only',
    'env.ariaSet': 'Set environment scope',
    'env.ariaCurrent': 'Environment scope ({label})',
    'env.clear': 'Clear environment scope',
    'composer.selectRepo': 'Select repository',
    'composer.clearRepo': 'Clear repository',
    'composer.workOn': 'Work on {repo}...',
    'composer.ask': 'Ask {platform}...',
    'section.pinned': 'Pinned',
    'section.projects': 'Projects',
    'section.recents': 'Recents',
    'section.createProject': 'Create or add local project',
    'section.noSessions': 'No sessions yet — tap ✎ to start',
    'section.more': 'More ({count})',
    'section.collapse': 'Collapse',
    'common.offline': 'offline',
    'common.currentDevice': 'This device',
    'browser.up': 'Up',
    'browser.upAria': 'Parent directory',
    'browser.home': 'Home',
    'browser.workspace': 'Workspace',
    'browser.loading': 'Loading directory...',
    'browser.empty': 'No subfolders in this directory',
    'browser.select': 'Select',
    'browser.useCurrent': 'Use current folder',
    'browser.selectCurrent': 'Select current folder',
    'browser.loadFailedFallback': 'Failed to load directory; enter path manually',
    'config.title': 'Device Config',
    'config.loading': 'Loading device config...',
    'config.loadError': 'Failed to load device config',
    'config.saveError': 'Failed to save device config',
    'config.workspaceRoot': 'Workspace Root (workspace_root)',
    'config.workspacePlaceholder': 'e.g. ~/workspace or /Users/you/workspace',
    'config.workspaceHint': 'Directory scanned for local Git repos and used for new projects.',
    'config.browse': 'Browse',
    'config.collapseBrowser': 'Hide',
    'config.defaultEngine': 'Default Engine',
    'config.approvalMode': 'Default Approval Mode',
    'config.approvalAuto': 'Auto (full write)',
    'config.approvalAsk': 'Ask (approve writes)',
    'config.approvalReadOnly': 'Read-only',
    'config.timeout': 'Idle Timeout (sec)',
    'config.maxSlots': 'Max Concurrent Slots',
    'config.maxWorktrees': 'Max Worktrees',
    'config.worktreeTtl': 'Worktree TTL (hours)',
    'config.webhooks': 'Notification Webhooks',
    'config.webhooksHint': 'Supports Feishu / Slack / Discord / Generic webhooks. Leave secret blank to keep existing.',
    'config.addWebhook': '+ Add Webhook',
    'config.webhookNamePlaceholder': 'Name (optional, e.g. Alerts)',
    'config.webhookTypeAuto': 'Auto-detect',
    'config.webhookTypeFeishu': 'Feishu',
    'config.webhookTypeGeneric': 'Generic Webhook',
    'config.webhookEnabled': 'Enabled',
    'config.webhookRemoveAria': 'Remove webhook',
    'config.webhookSecretConfigured': 'Secret configured (leave blank to keep)',
    'config.webhookSecretPlaceholder': 'Signing secret (optional)',
    'config.webhookEventCompleted': 'Completed',
    'config.webhookEventFailed': 'Failed',
    'config.webhookEventApproval': 'Approval',
    'config.save': 'Save Config',
    'config.saving': 'Saving...',
    'config.cancel': 'Cancel',
    'config.savedToast': 'Device config saved and applied',
    'project.title': 'Create project',
    'project.namePlaceholder': 'Project name',
    'project.sourceFolders': 'Source folders',
    'project.addFolderOn': 'Add a folder on',
    'project.addBtn': 'Add',
    'project.browseOnDevice': 'Choose a folder on {device}',
    'project.folderOn': 'Folder path on {device}',
    'project.browseDir': 'Browse',
    'project.manualPath': 'Manual path',
    'project.change': 'Change',
    'project.confirm': 'Confirm',
    'project.cancel': 'Cancel',
    'project.create': 'Create',
    'project.creating': 'Creating...',
    'project.pathHint': 'Existing folders are bound directly; missing folders are created and initialized with Git (main).',
    'project.defaultHint': 'If no folder is added, a new project will be initialized under {device}\'s default workspace_root.',
    'project.browseFailed': 'Unable to read device directory',
    'project.browseSwitchedManual': '{msg}. Switched to manual path input.',
    'project.invalidName': 'Project name can only contain letters, numbers, underscores, dots, and hyphens',
    'project.invalidPath': 'Invalid project path',
    'project.createFailed': 'Failed to create project',
  },
}

export function t(key: string, params?: Record<string, string | number>): string {
  const dict = MESSAGES[locale.value] || MESSAGES.en
  let text = dict[key] ?? MESSAGES.en[key] ?? key
  if (params) {
    for (const [k, v] of Object.entries(params)) {
      text = text.replace(new RegExp(`\\{${k}\\}`, 'g'), String(v))
    }
  }
  return text
}
