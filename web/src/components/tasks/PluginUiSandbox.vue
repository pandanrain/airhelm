<template>
  <div class="plugin-ui-frame-wrap">
    <div v-if="loading && !sandboxedHtml" class="plugin-ui-state">
      <span class="plugin-ui-spinner"></span>
      <span>{{ t('sources.loadingPlugin', { name: plugin.name }) }}</span>
    </div>
    <div v-else-if="errorMessage" class="plugin-ui-state is-error">
      <p>{{ errorMessage }}</p>
      <button type="button" class="plugin-ui-retry-btn" @click="loadUI(true)">{{ t('common.retry') }}</button>
    </div>
    <iframe
      v-else-if="sandboxedHtml"
      ref="frameRef"
      :key="frameKey"
      class="plugin-ui-iframe"
      sandbox="allow-scripts"
      referrerpolicy="no-referrer"
      :src="sandboxSrc"
    />
  </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  getAgentSourceDetail,
  getAgentSourceItems,
  getAgentSourceUI,
  type SourceItem,
  type SourcePluginDescriptor
} from '@agent/api/agent'
import { resolveAssetUrl } from '@agent/utils/assetUrl'
import { toast } from '@agent/utils/toast'
import { t } from '@agent/i18n'

const props = defineProps<{
  plugin: SourcePluginDescriptor
  deviceId?: string
  renderPrompt?: (plugin: SourcePluginDescriptor, items: SourceItem[]) => string
}>()

const emit = defineEmits<{
  (e: 'loading-change', loading: boolean): void
  (e: 'dispatch', payload: { plugin: SourcePluginDescriptor; items: SourceItem[]; prompt: string }): void
  (e: 'preview-image', url: string, title?: string): void
  (e: 'close'): void
}>()

const THEME_VAR_NAMES = [
  '--theme-primary', '--theme-primary-hover', '--theme-primary-active',
  '--theme-primary-light', '--theme-primary-border', '--theme-primary-text', '--theme-primary-focus',
  '--agent-canvas', '--agent-surface', '--agent-soft', '--agent-hover',
  '--agent-border', '--agent-border-strong',
  '--agent-text', '--agent-text-secondary', '--agent-text-muted', '--agent-text-quiet',
  '--agent-blue-surface', '--agent-blue-border', '--agent-blue-text',
  '--agent-green-surface', '--agent-green-border', '--agent-green-text',
  '--agent-red-surface', '--agent-red-border', '--agent-red-text',
  '--agent-amber-surface', '--agent-amber-border', '--agent-amber-text'
]

const sandboxSrc = `${import.meta.env.BASE_URL || '/'}plugin-sandbox.html`.replace(/\/{2,}/g, '/')
const frameRef = ref<HTMLIFrameElement | null>(null)
const loading = ref(false)
const errorMessage = ref('')
const sandboxedHtml = ref('')
const frameKey = ref(0)
const uiCache = new Map<string, { html: string; hash: string }>()

let activeChannelToken = ''
let mountedFrameKey = -1
let themeObserver: MutationObserver | null = null

function currentThemeMode(): 'light' | 'dark' {
  if (typeof document === 'undefined') return 'light'
  return document.documentElement.getAttribute('data-agent-theme') === 'dark' ? 'dark' : 'light'
}

function readThemeVars(): Record<string, string> {
  const out: Record<string, string> = {}
  if (typeof window === 'undefined' || typeof document === 'undefined') return out
  const cs = getComputedStyle(document.documentElement)
  for (const name of THEME_VAR_NAMES) {
    const val = cs.getPropertyValue(name).trim()
    if (val) out[name] = val
  }
  return out
}

function makeChannelToken(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID()
  }
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`
}

function buildSandboxedHtml(rawHtml: string, plugin: SourcePluginDescriptor, channelToken: string): string {
  const csp = "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src blob: data:; font-src data:; connect-src 'none'; form-action 'none'; base-uri 'none';"
  const initData = {
    token: channelToken,
    plugin: {
      id: plugin.id,
      name: plugin.name,
      description: plugin.description || '',
      icon: plugin.icon || '',
      fields: plugin.fields || [],
      promptTemplate: plugin.promptTemplate || ''
    },
    theme: currentThemeMode(),
    vars: readThemeVars()
  }
  const safeInitJson = JSON.stringify(initData).replace(/</g, '\\u003c')
  const bootstrap = [
    `<meta http-equiv="Content-Security-Policy" content="${csp}">`,
    `<scr` + `ipt>(function(){`,
    `var INIT=${safeInitJson};`,
    `var TOK=INIT.token,seq=0,pending={},themeCbs=[],refreshCbs=[],assetCache={};`,
    `function applyTheme(mode,vars){`,
    `  var root=document.documentElement;`,
    `  root.setAttribute('data-agent-theme',mode==='dark'?'dark':'light');`,
    `  if(vars){Object.keys(vars).forEach(function(k){root.style.setProperty(k,vars[k]);});}`,
    `}`,
    `applyTheme(INIT.theme,INIT.vars);`,
    `function call(method,params){`,
    `  return new Promise(function(resolve,reject){`,
    `    var id='req_'+(++seq);`,
    `    pending[id]={resolve:resolve,reject:reject};`,
    `    window.parent.postMessage({source:'airhelm-plugin-ui',token:TOK,id:id,method:method,params:params||{}},'*');`,
    `  });`,
    `}`,
    `window.addEventListener('message',function(ev){`,
    `  var d=ev&&ev.data; if(!d||d.token!==TOK)return;`,
    `  if(d.type==='reply'&&d.id&&pending[d.id]){`,
    `    var p=pending[d.id]; delete pending[d.id];`,
    `    if(d.error)p.reject(new Error(d.error)); else p.resolve(d.result);`,
    `    return;`,
    `  }`,
    `  if(d.type==='event'){`,
    `    if(d.event==='theme'){`,
    `      window.airhelm.theme=d.theme;`,
    `      applyTheme(d.theme,d.vars);`,
    `      themeCbs.forEach(function(fn){try{fn(d.theme,d.vars);}catch(e){}});`,
    `    }else if(d.event==='refresh'){`,
    `      refreshCbs.forEach(function(fn){try{fn();}catch(e){}});`,
    `    }`,
    `  }`,
    `});`,
    `window.airhelm={`,
    `  plugin:INIT.plugin,`,
    `  theme:INIT.theme,`,
    `  list:function(opts){return call('list',opts||{});},`,
    `  detail:function(id){return call('detail',{id:id});},`,
    `  loadAsset:function(att){`,
    `    var k=(att&&(att.key||att.previewUrl||att.url))||'';`,
    `    if(!k)return Promise.resolve('');`,
    `    if(assetCache[k])return assetCache[k];`,
    `    var p=call('asset',{attachment:att}).then(function(res){`,
    `      if(!res||!res.buffer)return '';`,
    `      return URL.createObjectURL(new Blob([res.buffer],{type:res.mime||'image/png'}));`,
    `    }).catch(function(){delete assetCache[k];return '';});`,
    `    assetCache[k]=p; return p;`,
    `  },`,
    `  previewImage:function(att,title){return call('previewImage',{attachment:att,title:title||''});},`,
    `  dispatch:function(items,prompt){return call('dispatch',{items:items||[],prompt:prompt||''});},`,
    `  getState:function(key,fallback){return call('getState',{key:key,fallback:fallback});},`,
    `  setState:function(key,value){return call('setState',{key:key,value:value});},`,
    `  toast:function(level,message){return call('toast',{level:level,message:message});},`,
    `  openUrl:function(url){return call('openUrl',{url:url});},`,
    `  close:function(){return call('close',{});},`,
    `  onThemeChange:function(fn){if(typeof fn==='function')themeCbs.push(fn);},`,
    `  onRefresh:function(fn){if(typeof fn==='function')refreshCbs.push(fn);}`,
    `};`,
    `})();</scr` + `ipt>`
  ].join('\n')

  if (/<head[^>]*>/i.test(rawHtml)) {
    return rawHtml.replace(/<head[^>]*>/i, (m) => `${m}\n${bootstrap}`)
  }
  if (/<html[^>]*>/i.test(rawHtml)) {
    return rawHtml.replace(/<html[^>]*>/i, (m) => `${m}\n<head>${bootstrap}</head>`)
  }
  return `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">${bootstrap}</head><body>${rawHtml}</body></html>`
}

function postToFrame(payload: any, transfer?: Transferable[]) {
  const win = frameRef.value?.contentWindow
  if (!win) return
  if (transfer && transfer.length > 0) {
    win.postMessage(payload, '*', transfer)
  } else {
    win.postMessage(payload, '*')
  }
}

function pluginStateKey(pluginId: string, key: string): string {
  return `airhelm_plugin_state::${pluginId}::${key}`
}

async function loadUI(forceRefresh = false) {
  const plugin = props.plugin
  const cacheKey = `${props.deviceId || ''}::${plugin.id}`
  const prevHash = uiCache.get(cacheKey)?.hash || ''
  if (forceRefresh) {
    uiCache.delete(cacheKey)
  } else {
    const cached = uiCache.get(cacheKey)
    if (cached) {
      activeChannelToken = makeChannelToken()
      sandboxedHtml.value = buildSandboxedHtml(cached.html, plugin, activeChannelToken)
      frameKey.value++
      errorMessage.value = ''
      return
    }
  }

  loading.value = true
  emit('loading-change', true)
  errorMessage.value = ''
  try {
    const res = await getAgentSourceUI(plugin.id, props.deviceId || undefined)
    const html = res?.html || ''
    const hash = res?.hash || ''
    if (!html) throw new Error(t('sources.pluginEmpty'))
    uiCache.set(cacheKey, { html, hash })
    if (!forceRefresh || !sandboxedHtml.value || hash !== prevHash) {
      activeChannelToken = makeChannelToken()
      sandboxedHtml.value = buildSandboxedHtml(html, plugin, activeChannelToken)
      frameKey.value++
    } else {
      postToFrame({ token: activeChannelToken, type: 'event', event: 'refresh' })
    }
  } catch (err: any) {
    errorMessage.value = err?.response?.data?.error || err?.response?.data?.message || err?.message || t('sources.pluginLoadFailed')
  } finally {
    loading.value = false
    emit('loading-change', false)
  }
}

async function handleBridgeCall(method: string, params: any): Promise<{ result: any; transfer?: Transferable[] }> {
  const plugin = props.plugin
  switch (method) {
    case 'list': {
      const res = await getAgentSourceItems(plugin.id, {
        query: typeof params?.query === 'string' ? params.query : undefined,
        params: params?.params && typeof params.params === 'object' ? params.params : undefined,
        limit: typeof params?.limit === 'number' ? params.limit : undefined,
        refresh: Boolean(params?.refresh),
        deviceId: props.deviceId || undefined
      })
      return {
        result: {
          items: Array.isArray(res?.items) ? res.items : [],
          meta: res?.meta || {},
          cached: Boolean(res?.cached)
        }
      }
    }
    case 'detail': {
      const id = String(params?.id || '').trim()
      if (!id) throw new Error('Missing item id')
      const res = await getAgentSourceDetail(plugin.id, id, props.deviceId || undefined)
      return { result: { item: res?.item || null } }
    }
    case 'asset': {
      const att = params?.attachment
      const url = resolveAssetUrl(att)
      if (!url) return { result: { buffer: null, mime: '' } }
      let parsed: URL
      try {
        parsed = new URL(url, window.location.origin)
      } catch {
        throw new Error('Invalid asset URL')
      }
      if (
        parsed.origin !== window.location.origin ||
        parsed.pathname !== '/api/agent/assets/view' ||
        !parsed.searchParams.get('key')
      ) {
        throw new Error('Asset bridge only permits same-origin /api/agent/assets/view keys')
      }
      const resp = await fetch(parsed.toString(), { credentials: 'include' })
      if (!resp.ok) throw new Error(`Asset HTTP ${resp.status}`)
      const mime = resp.headers.get('content-type') || att?.type || 'image/png'
      const buffer = await resp.arrayBuffer()
      return { result: { buffer, mime }, transfer: [buffer] }
    }
    case 'previewImage': {
      const att = params?.attachment
      const url = resolveAssetUrl(att)
      if (url) {
        emit('preview-image', url, String(params?.title || att?.name || t('lightbox.previewTitle')))
      }
      return { result: true }
    }
    case 'dispatch': {
      const selected = Array.isArray(params?.items) ? (params.items as SourceItem[]) : []
      const customPrompt = typeof params?.prompt === 'string' ? params.prompt.trim() : ''
      if (selected.length === 0 && !customPrompt) {
        throw new Error('No items selected')
      }
      const prompt = customPrompt || (props.renderPrompt ? props.renderPrompt(plugin, selected) : '')
      emit('dispatch', { plugin, items: selected, prompt })
      emit('close')
      return { result: true }
    }
    case 'getState': {
      const k = String(params?.key || '').trim()
      if (!k) return { result: params?.fallback ?? null }
      try {
        const raw = localStorage.getItem(pluginStateKey(plugin.id, k))
        return { result: raw !== null ? JSON.parse(raw) : (params?.fallback ?? null) }
      } catch {
        return { result: params?.fallback ?? null }
      }
    }
    case 'setState': {
      const k = String(params?.key || '').trim()
      if (!k) return { result: false }
      try {
        if (params?.value === undefined || params?.value === null) {
          localStorage.removeItem(pluginStateKey(plugin.id, k))
        } else {
          localStorage.setItem(pluginStateKey(plugin.id, k), JSON.stringify(params.value))
        }
        return { result: true }
      } catch {
        return { result: false }
      }
    }
    case 'toast': {
      const level = String(params?.level || 'info')
      const msg = String(params?.message || '')
      if (msg) {
        if (level === 'error') toast.error(msg)
        else if (level === 'warning') toast.warning(msg)
        else toast.success(msg)
      }
      return { result: true }
    }
    case 'openUrl': {
      const raw = String(params?.url || '').trim()
      if (!raw) return { result: false }
      let parsed: URL
      try {
        parsed = new URL(raw)
      } catch {
        throw new Error('Invalid URL')
      }
      if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
        throw new Error('Only http/https URLs are allowed')
      }
      window.open(parsed.toString(), '_blank', 'noopener,noreferrer')
      return { result: true }
    }
    case 'close': {
      emit('close')
      return { result: true }
    }
    default:
      throw new Error(`Unsupported bridge method: ${method}`)
  }
}

function onIframeMessage(ev: MessageEvent) {
  if (!frameRef.value || ev.source !== frameRef.value.contentWindow) return
  if (ev.origin && ev.origin !== 'null') return
  const data = ev.data
  if (data && data.source === 'airhelm-plugin-sandbox' && data.type === 'ready') {
    if (sandboxedHtml.value && mountedFrameKey !== frameKey.value) {
      mountedFrameKey = frameKey.value
      postToFrame({ source: 'airhelm-plugin-host', type: 'mount', html: sandboxedHtml.value })
    }
    return
  }
  if (!data || data.source !== 'airhelm-plugin-ui' || data.token !== activeChannelToken || !data.id) return
  void handleBridgeCall(String(data.method || ''), data.params)
    .then(({ result, transfer }) => {
      postToFrame({ token: activeChannelToken, type: 'reply', id: data.id, result }, transfer)
    })
    .catch((err: any) => {
      postToFrame({
        token: activeChannelToken,
        type: 'reply',
        id: data.id,
        error: err?.response?.data?.error || err?.response?.data?.message || err?.message || 'Bridge error'
      })
    })
}

watch(
  () => [props.plugin.id, props.deviceId],
  () => {
    sandboxedHtml.value = ''
    errorMessage.value = ''
    void loadUI(false)
  },
  { immediate: true }
)

onMounted(() => {
  window.addEventListener('message', onIframeMessage)
  if (typeof MutationObserver !== 'undefined') {
    themeObserver = new MutationObserver(() => {
      if (activeChannelToken) {
        postToFrame({
          token: activeChannelToken,
          type: 'event',
          event: 'theme',
          theme: currentThemeMode(),
          vars: readThemeVars()
        })
      }
    })
    themeObserver.observe(document.documentElement, { attributes: true, attributeFilter: ['data-agent-theme'] })
  }
})

onBeforeUnmount(() => {
  window.removeEventListener('message', onIframeMessage)
  themeObserver?.disconnect()
  themeObserver = null
})

defineExpose({
  refresh: () => loadUI(true)
})
</script>

<style scoped>
.plugin-ui-frame-wrap {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.plugin-ui-iframe {
  width: 100%;
  flex: 1;
  min-height: 0;
  border: none;
  display: block;
  background: transparent;
}

.plugin-ui-state {
  padding: 48px 16px;
  text-align: center;
  color: var(--agent-text-muted, #64748b);
  font-size: 13px;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
}

.plugin-ui-state.is-error {
  color: var(--agent-red-text, #ef4444);
}

.plugin-ui-spinner {
  display: inline-block;
  width: 20px;
  height: 20px;
  border: 2px solid var(--agent-border, #e2e8f0);
  border-top-color: var(--theme-primary, #4f46e5);
  border-radius: 50%;
  animation: plugin-ui-spin 0.8s linear infinite;
}

.plugin-ui-retry-btn {
  padding: 6px 14px;
  border-radius: 8px;
  border: 1px solid var(--agent-border, #cbd5e1);
  background: transparent;
  color: var(--agent-text, #0f172a);
  cursor: pointer;
}

@keyframes plugin-ui-spin {
  to { transform: rotate(360deg); }
}
</style>
