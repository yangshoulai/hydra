<template>
  <section class="panel-card">
    <header class="panel-card__header">
      <h3 class="panel-card__title">客户端请求头档案</h3>
      <n-button size="small" :disabled="profiles.length >= MAX_HEADER_PROFILES" @click="addProfile">添加档案</n-button>
    </header>
    <div class="panel-card__body">
      <p class="form-hint profile-hint">
        模型测试和渠道代理可选择这些档案，用于模拟特定客户端。鉴权和协议必需的请求头由系统处理；渠道按档案 ID 关联，修改 ID 或删除后，相关渠道不再附加请求头。
      </p>
      <n-empty v-if="profiles.length === 0" size="small" description="还没有档案，点击右上角添加" />
      <article v-for="(profile, index) in profiles" :key="profile.uid" class="profile">
        <div class="profile__row">
          <n-input v-model:value="profile.name" placeholder="名称，例如 Claude Code" />
          <n-input v-model:value="profile.id" placeholder="档案 ID，例如 claude_code" />
          <div class="profile__actions">
            <n-button size="small" quaternary :disabled="profiles.length >= MAX_HEADER_PROFILES" @click="duplicate(profile)">复制</n-button>
            <n-button size="small" quaternary type="error" @click="profiles.splice(index, 1)">删除</n-button>
          </div>
        </div>
        <div v-for="(header, headerIndex) in profile.headers" :key="header.uid" class="profile__row profile__row--header">
          <n-input v-model:value="header.name" size="small" placeholder="请求头，例如 anthropic-beta" />
          <n-input v-model:value="header.value" size="small" placeholder="值" />
          <div class="profile__actions">
            <n-button size="small" quaternary type="error" @click="profile.headers.splice(headerIndex, 1)">移除</n-button>
          </div>
        </div>
        <n-button size="small" dashed :disabled="profile.headers.length >= MAX_PROFILE_HEADERS" @click="addHeader(profile)">添加请求头</n-button>
      </article>
    </div>
  </section>
</template>

<script setup lang="ts">
import { NButton, NEmpty, NInput } from 'naive-ui'
import { MAX_HEADER_PROFILES, MAX_PROFILE_HEADERS, nextDraftUID, type HeaderProfileDraft } from '@/utils/modelTestClientHeaders'

const profiles = defineModel<HeaderProfileDraft[]>('profiles', { required: true })

function uniqueID(base: string): string {
  let id = base
  for (let n = 2; profiles.value.some((item) => item.id === id); n++) id = `${base}_${n}`
  return id
}

function addProfile() {
  profiles.value.push({ uid: nextDraftUID(), id: uniqueID('profile'), name: '', headers: [] })
}

function duplicate(profile: HeaderProfileDraft) {
  profiles.value.push({
    uid: nextDraftUID(),
    id: uniqueID(`${profile.id}_copy`),
    name: `${profile.name} 副本`,
    headers: profile.headers.map((header) => ({ ...header, uid: nextDraftUID() })),
  })
}

function addHeader(profile: HeaderProfileDraft) {
  profile.headers.push({ uid: nextDraftUID(), name: '', value: '' })
}
</script>

<style scoped>
.profile-hint {
  margin: 0 0 12px;
}

.profile {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 8px;
  padding: 12px;
  border: 1px solid var(--hydra-border);
  border-radius: var(--hydra-radius-md);
}

.profile + .profile {
  margin-top: 10px;
}

.profile__row {
  width: 100%;
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) 112px;
  gap: 8px;
  align-items: center;
}

.profile__row--header {
  padding-left: 12px;
}

.profile__actions {
  display: flex;
  justify-content: flex-end;
}

@media (max-width: 680px) {
  .profile__row {
    grid-template-columns: 1fr;
  }
}
</style>
