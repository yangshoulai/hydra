<template>
  <section class="panel-card">
    <header class="panel-card__header table-toolbar"><h3 class="panel-card__title">运行与存储</h3><div class="table-toolbar__actions"><n-button size="small" @click="loadStatus">刷新</n-button><n-button size="small" @click="exportConfig">导出脱敏设置</n-button><n-button size="small" :loading="creatingBackup" @click="createBackup">创建数据库备份</n-button></div></header>
    <div class="panel-card__body">
      <p v-if="error" class="form-hint">{{ error }}</p>
      <div v-if="status" class="storage-grid">
        <div>数据库 <strong>{{ size(status.database_bytes) }}</strong></div><div>WAL <strong>{{ size(status.wal_bytes) }}</strong></div>
        <div>请求报文 <strong>{{ size(status.request_log_bytes) }}</strong></div><div>日志目录合计 <strong>{{ size(status.system_log_bytes) }}</strong></div>
        <div>备份 <strong>{{ size(status.backup_bytes) }}</strong></div><div>最早请求 <strong>{{ status.oldest_request_at ? new Date(status.oldest_request_at).toLocaleString('zh-CN') : '暂无' }}</strong></div>
        <div>日志写入失败 <strong>{{ status.recorder_errors?.request_log || 0 }}</strong></div><div>用量写入失败 <strong>{{ status.recorder_errors?.usage || 0 }}</strong></div>
        <div v-for="item in queueStats" :key="item.key">{{ item.label }} <strong :class="{ 'storage-grid__alert': item.alert }">{{ item.value }}</strong></div>
      </div>
      <p v-if="status" class="form-hint">请求日志和报文保留 {{ status.log_retention_days }} 天；运行日志轮转保留 {{ status.system_log_max_age }} 天。用量明细独立保存，不随请求日志删除。</p>
      <p v-if="status" class="form-hint">最近清理：{{ cleanupText }} · 迁移版本：{{ status.migrations?.[0]?.Version || '尚无记录' }}</p>
      <div class="backup-panel">
        <div class="backup-panel__header"><strong>已有备份</strong><span class="form-hint">可下载历史数据库快照</span></div>
          <n-data-table :locale="{emptyText:'还没有数据库备份'}" :data="backups" :columns="backupColumns" :pagination="{pageSize:5}" :scroll-x="430" />
          <p class="form-hint">数据库备份包含密钥与访问令牌。恢复时停止服务，再使用备份替换数据库并处理对应 WAL/SHM 文件。</p>
      </div>
    </div>
  </section>
  <ConfigBundlePanel />
  <section class="panel-card">
    <header class="panel-card__header"><h3 class="panel-card__title">路由诊断</h3></header>
    <div class="panel-card__body">
      <div class="tools-controls">
        <n-select v-model:value="model" :options="modelOptions" filterable clearable placeholder="选择或搜索统一模型" />
        <n-select v-model:value="endpoint" :options="endpointOptions" placeholder="端点类型" />
        <n-select v-model:value="tokenID" :options="tokenOptions" clearable placeholder="访问令牌（可选）" />
        <n-button :loading="diagnosing" @click="diagnose">检查路由</n-button>
      </div>
      <p class="form-hint">只检查配置和熔断状态，不调用模型。未填写令牌时不校验令牌权限。</p>
      <p v-if="diagnosisNote" class="form-hint">{{ diagnosisNote }}</p>
      <n-data-table v-if="routes" :locale="{emptyText:'没有渠道配置了该模型'}" :data="routes" :columns="routeColumns" :pagination="false" :scroll-x="700" />
    </div>
  </section>
  <section class="panel-card">
    <header class="panel-card__header table-toolbar"><div><h3 class="panel-card__title">客户端接入</h3><p class="panel-card__subtitle">使用兼容的 OpenAI 或 Anthropic 接口接入网关</p></div><n-button size="small" @click="copyExample">复制全部示例</n-button></header>
    <div class="panel-card__body">
      <div class="client-url-field">
        <span class="client-url-field__label">网关 Base URL <em>可修改</em></span>
        <n-input-group>
          <n-input v-model:value="baseURL" placeholder="网关 Base URL，例如 https://gateway.example.com/v1" />
          <n-button @click="copyBaseURL">复制地址</n-button>
        </n-input-group>
      </div>
      <p class="form-hint">Codex 使用 Responses，Claude Code 使用 Messages。将访问令牌保存到 HYDRA_API_KEY 环境变量，再替换 YOUR_MODEL。</p>
      <div class="example-list">
        <article v-for="item in examples" :key="item.key" class="example-card">
          <div class="example-card__head"><div><strong>{{ item.title }}</strong><span>{{ item.description }}</span></div><n-button size="tiny" secondary @click="copyCommand(item.command)">复制</n-button></div>
          <pre>{{ item.command }}</pre>
        </article>
      </div>
    </div>
  </section>
</template>
<script setup lang="ts">
import { computed, h, onMounted, ref, watch } from 'vue'
import { NButton, NDataTable, NInput, NInputGroup, NSelect, useDialog, useMessage, type DataTableColumns } from 'naive-ui'
import { apiClient } from '@/services/api'
import { modelApi } from '@/services/modelService'
import { tokensService } from '@/services/tokensService'
import { getErrorMessage } from '@/utils/error'
import ConfigBundlePanel from '@/components/ConfigBundlePanel.vue'
const props=defineProps<{serverPort:number}>()
const message=useMessage(),dialog=useDialog()
interface StorageStatus {database_bytes:number;wal_bytes:number;request_log_bytes:number;system_log_bytes:number;backup_bytes:number;oldest_request_at:string|null;recorder_errors:Record<string,number>;recorder_queues?:Record<string,{length:number;capacity:number;dropped:number}>;log_retention_days:number;system_log_max_age:number;migrations:Array<{Version:string}>;jobs:Record<string,{finished_at:string;success:boolean;error:string}>}
interface Backup {name:string;size:number;created_at:string}
interface Route {channel_name:string;channel_model:string;weight:number;priority?:number;active_tier?:boolean;available:boolean;reasons:string[];keys:Array<{id:number;name:string;group:string;available:boolean;reason:string}>}
const status=ref<StorageStatus|null>(null),backups=ref<Backup[]>([]),error=ref(''),creatingBackup=ref(false),diagnosing=ref(false)
const model=ref<string|null>(null),endpoint=ref('OpenAIResponses'),tokenID=ref<number|null>(null),routes=ref<Route[]|null>(null),diagnosisNote=ref('')
const modelOptions=ref<Array<{label:string;value:string}>>([])
const tokenOptions=ref<Array<{label:string;value:number}>>([])
const defaultBaseURL = location.port === '5173' ? `${location.protocol}//${location.hostname}:${props.serverPort}/v1` : `${location.origin}/v1`
const baseURL=ref(localStorage.getItem('hydra-client-base-url') || defaultBaseURL)
const endpointOptions=[{label:'OpenAI Responses',value:'OpenAIResponses'},{label:'OpenAI Chat Completions',value:'OpenAIChatCompletions'},{label:'Anthropic Messages',value:'AnthropicMessages'}]
const queueLabels:Record<string,string>={request_log:'日志写入队列',usage:'用量写入队列'}
const queueStats=computed(()=>Object.entries(status.value?.recorder_queues||{}).map(([key,q])=>({key,label:queueLabels[key]||key,value:`${q.length} / ${q.capacity}${q.dropped?` · 已丢弃 ${q.dropped}`:''}`,alert:q.dropped>0||q.length>=q.capacity*0.8})))
const cleanupText=computed(()=>{const job=status.value?.jobs['request-log-cleanup'];return job?`${new Date(job.finished_at).toLocaleString('zh-CN')} · ${job.success?'成功':job.error}`:'本次启动后尚未执行'})
function size(value:number){if(value>=1024**3)return `${(value/1024**3).toFixed(2)} GiB`;if(value>=1024**2)return `${(value/1024**2).toFixed(2)} MiB`;return `${(value/1024).toFixed(1)} KiB`}
const backupColumns:DataTableColumns<Backup>=[{title:'文件',key:'name',minWidth:240},{title:'大小',key:'size',width:100,render:row=>size(row.size)},{title:'下载',key:'download',width:90,fixed:'right',render:row=>h(NButton,{size:'small',onClick:()=>download(`/admin/api/system/backups/${encodeURIComponent(row.name)}`,row.name)},{default:()=> '下载'})}]
const routeColumns:DataTableColumns<Route>=[{title:'渠道',key:'channel_name',minWidth:150},{title:'渠道模型',key:'channel_model',minWidth:180},{title:'优先级',key:'priority',width:80,render:row=>String(row.priority??0)},{title:'权重',key:'weight',width:80},{title:'结果',key:'available',width:110,render:row=>!row.available?'不可路由':row.active_tier?'可路由':'备用（低优先级）'},{title:'原因 / 密钥',key:'reasons',minWidth:260,render:row=>[...row.reasons,...row.keys.map(key=>`#${key.id} ${key.name||key.group}：${key.available?'可用':key.reason}`)].join('；')}]
async function loadStatus(){try{const [s,b]=await Promise.all([apiClient.get('/admin/api/system/status'),apiClient.get('/admin/api/system/backups')]);status.value=s.data.data;backups.value=b.data.data;error.value=''}catch(err){error.value=getErrorMessage(err,'获取存储状态失败')}}
async function loadDiagnosisOptions(){try{const [models,tokens]=await Promise.all([modelApi.list({page:1,page_size:1000,sort_by:'name',sort_order:'asc'}),tokensService.list({page:1,page_size:1000,status:'active',sort_by:'created_at',sort_order:'desc'})]);modelOptions.value=models.items.map(item=>({label:item.name,value:item.name}));tokenOptions.value=tokens.items.map(item=>({label:`${item.name}（${item.token_preview}）`,value:item.id}))}catch{/* 选项加载失败时不阻断其它运维功能 */}}
async function copyBaseURL(){try{await navigator.clipboard.writeText(baseURL.value);message.success('已复制网关地址')}catch{message.error('复制失败，请手动选择地址')}}
function persistBaseURL(value:string){const normalized=value.trim();if(normalized)localStorage.setItem('hydra-client-base-url',normalized)}
watch(baseURL, persistBaseURL)
async function download(path:string,name:string){try{const response=await apiClient.get(path,{responseType:'blob'});const url=URL.createObjectURL(response.data);const link=document.createElement('a');link.href=url;link.download=name;link.click();setTimeout(()=>URL.revokeObjectURL(url),1000)}catch(err){message.error(getErrorMessage(err,'下载失败'))}}
async function exportConfig(){await download('/admin/api/system/config-export','hydra-settings.json')}
function createBackup(){dialog.warning({title:'创建数据库备份',content:'将生成包含渠道密钥和访问令牌的完整一致性备份，请妥善保管。',positiveText:'创建备份',negativeText:'取消',onPositiveClick:async()=>{creatingBackup.value=true;try{await apiClient.post('/admin/api/system/backups');message.success('备份已创建');await loadStatus()}catch(err){message.error(getErrorMessage(err,'创建备份失败'))}finally{creatingBackup.value=false}}})}
async function diagnose(){const selectedModel=model.value?.trim();if(!selectedModel){message.error('请选择模型');return}diagnosing.value=true;try{const response=await apiClient.get('/admin/api/system/route-diagnosis',{params:{model:selectedModel,endpoint:endpoint.value,access_token_id:tokenID.value||undefined}});routes.value=response.data.data;diagnosisNote.value=response.data.note}catch(err){message.error(getErrorMessage(err,'路由诊断失败'))}finally{diagnosing.value=false}}
function quote(value:string){return `'${value.split("'").join("'\\''")}'`}
const example=computed(()=>{const base=baseURL.value.replace(/\/$/,'');return `# 获取模型列表\ncurl ${quote(base+'/models')} \\\n  -H "Authorization: Bearer $HYDRA_API_KEY"\n\n# Codex / Responses\ncurl ${quote(base+'/responses')} \\\n  -H "Authorization: Bearer $HYDRA_API_KEY" \\\n  -H 'Content-Type: application/json' \\\n  -d '{"model":"YOUR_MODEL","input":"你好","stream":true}'\n\n# Claude Code / Messages\ncurl ${quote(base+'/messages')} \\\n  -H "x-api-key: $HYDRA_API_KEY" \\\n  -H 'anthropic-version: 2023-06-01' \\\n  -H 'Content-Type: application/json' \\\n  -d '{"model":"YOUR_MODEL","max_tokens":1024,"messages":[{"role":"user","content":"你好"}]}'`})
const examples = computed(() => {
  const base = baseURL.value.replace(/\/$/, '')
  return [
    { key: 'models', title: '获取模型列表', description: '验证网关地址和访问令牌是否可用', command: `curl ${quote(base + '/models')} \\\n  -H "Authorization: Bearer $HYDRA_API_KEY"` },
    { key: 'responses', title: 'Codex / Responses', description: '适用于支持 OpenAI Responses API 的客户端', command: `curl ${quote(base + '/responses')} \\\n  -H "Authorization: Bearer $HYDRA_API_KEY" \\\n  -H 'Content-Type: application/json' \\\n  -d '{"model":"YOUR_MODEL","input":"你好","stream":true}'` },
    { key: 'messages', title: 'Claude Code / Messages', description: '适用于 Anthropic Messages API 的客户端', command: `curl ${quote(base + '/messages')} \\\n  -H "x-api-key: $HYDRA_API_KEY" \\\n  -H 'anthropic-version: 2023-06-01' \\\n  -H 'Content-Type: application/json' \\\n  -d '{"model":"YOUR_MODEL","max_tokens":1024,"messages":[{"role":"user","content":"你好"}]}'` },
  ]
})
async function copyExample(){try{await navigator.clipboard.writeText(example.value);message.success('已复制接入示例')}catch{message.error('复制失败，请手动选择示例')}}
async function copyCommand(command: string){try{await navigator.clipboard.writeText(command);message.success('已复制命令')}catch{message.error('复制失败，请手动选择命令')}}
onMounted(()=>{void loadStatus();void loadDiagnosisOptions();persistBaseURL(baseURL.value)})
</script>
<style scoped>
.storage-grid {display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:12px;font-size:13px}
.storage-grid>div {display:flex;justify-content:space-between;gap:12px}
.storage-grid__alert {color:#b42318}
.backup-panel { margin-top: 18px; padding-top: 16px; border-top: 1px solid var(--hydra-border); }
.backup-panel__header { display:flex; align-items:center; gap:10px; margin-bottom:10px; }
.tools-controls {display:grid;grid-template-columns:2fr 2fr 1fr auto;gap:8px}
.panel-card__subtitle { margin: 3px 0 0; color: var(--hydra-text-tertiary); font-size: 12px; }
.example-list { display:grid; gap:10px; margin-top:14px; }
.example-card { overflow:hidden; border:1px solid var(--hydra-border); border-radius:10px; background:rgba(248,248,248,.72); }
.example-card__head { display:flex; align-items:center; justify-content:space-between; gap:12px; padding:10px 12px; border-bottom:1px solid var(--hydra-border); background:rgba(255,255,255,.78); }
.example-card__head > div { display:flex; flex-direction:column; gap:2px; min-width:0; }
.example-card__head strong { font-size:13px; font-weight:650; }
.example-card__head span { color:var(--hydra-text-tertiary); font-size:11px; }
.client-url-field { display:grid; gap:6px; }
.client-url-field__label { color:var(--hydra-text-secondary); font-size:12px; font-weight:600; }
.client-url-field__label em { margin-left:6px; color:var(--hydra-text-tertiary); font-size:11px; font-style:normal; font-weight:400; }
pre { margin:0; padding:12px; color:#262626; font:12px/1.7 ui-monospace,SFMono-Regular,Menlo,monospace; white-space:pre-wrap; overflow-wrap:anywhere; }
@media(max-width:720px){.storage-grid,.tools-controls {grid-template-columns:1fr}}
</style>
