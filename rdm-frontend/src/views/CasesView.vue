<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import awardsApi from '../api/awards'
import StatusNote from '../components/StatusNote.vue'
import UiButton from '../components/UiButton.vue'
import type { AssignedNominee, EntityId, NominationCaseInput, NominationStatus } from '../types'

type FetchStatus = 'loading' | 'ready' | 'error'

const status = ref<FetchStatus>('loading')
const error = ref<string | null>(null)
const assignments = ref<AssignedNominee[]>([])
const season = ref<NominationStatus | null>(null)
const drafts = reactive<Record<string, NominationCaseInput>>({})
const saving = reactive<Record<string, boolean>>({})
const saveErrors = reactive<Record<string, string | null>>({})
const saved = reactive<Record<string, boolean>>({})

function unwrapAssignments(payload: unknown): AssignedNominee[] {
  if (Array.isArray(payload)) return payload as AssignedNominee[]
  if (!payload || typeof payload !== 'object') return []
  const record = payload as Record<string, unknown>
  if (Array.isArray(record.assignments)) return record.assignments as AssignedNominee[]
  if (Array.isArray(record.data)) return record.data as AssignedNominee[]
  return []
}

async function loadCases(): Promise<void> {
  status.value = 'loading'
  error.value = null
  try {
    const [phase, assigned] = await Promise.all([
      awardsApi.getNominationStatus(),
      awardsApi.listMyAssignedNominees(),
    ])
    season.value = phase
    assignments.value = unwrapAssignments(assigned)
    for (const nominee of assignments.value) {
      drafts[String(nominee.id)] = {
        text: nominee.myCase?.text ?? '',
        imageUrls: [...(nominee.myCase?.imageUrls ?? [''])],
      }
    }
    status.value = 'ready'
  } catch (cause) {
    error.value = (cause as Error).message
    status.value = 'error'
  }
}

function addImage(nomineeId: EntityId): void {
  drafts[String(nomineeId)]?.imageUrls.push('')
}

function removeImage(nomineeId: EntityId, index: number): void {
  const images = drafts[String(nomineeId)]?.imageUrls
  if (!images) return
  images.splice(index, 1)
  if (images.length === 0) images.push('')
}

function validImageUrls(urls: string[]): boolean {
  return urls.every((value) => {
    if (!value.trim()) return true
    try {
      const url = new URL(value.trim())
      return url.protocol === 'https:' || url.protocol === 'http:'
    } catch {
      return false
    }
  })
}

async function saveCase(nominee: AssignedNominee): Promise<void> {
  const key = String(nominee.id)
  const draft = drafts[key]
  if (!draft || saving[key]) return
  const text = draft.text.trim()
  const imageUrls = draft.imageUrls.map((url) => url.trim()).filter(Boolean)
  saveErrors[key] = null
  saved[key] = false

  if (!text) {
    saveErrors[key] = 'Write a short case before saving.'
    return
  }
  if (text.length > 500) {
    saveErrors[key] = 'Your case must be 500 characters or fewer.'
    return
  }
  if (!validImageUrls(imageUrls)) {
    saveErrors[key] = 'Each image must use a valid http or https link.'
    return
  }

  saving[key] = true
  try {
    await awardsApi.saveMyCase(nominee.id, { text, imageUrls })
    saved[key] = true
  } catch (cause) {
    saveErrors[key] = (cause as Error).message
  } finally {
    saving[key] = false
  }
}

onMounted(() => loadCases())
</script>

<template>
  <div class="cases-view">
    <header class="cases-head">
      <p class="eyebrow">THE JURY’S BRIEF</p>
      <h1 class="display">Make your case</h1>
      <p class="intro">For the nominees entrusted to you, tell the voters what makes the work worthy of the honor.</p>
      <p v-if="season" class="phase" :class="{ 'phase--closed': season.isVotingOpen }">
        {{ season.isVotingOpen ? 'Voting is underway · cases are closed' : 'Cases are open for your assigned nominees' }}
      </p>
    </header>

    <div v-if="status === 'loading'" class="state">Loading your assignments…</div>
    <StatusNote v-else-if="status === 'error'" tone="error" title="Assignments didn’t load" :message="error">
      <div class="actions"><UiButton size="sm" variant="ghost" @click="loadCases">Try again</UiButton></div>
    </StatusNote>
    <StatusNote
      v-else-if="assignments.length === 0"
      title="No assignments yet"
      message="When you’re assigned to write a case for a nominee, it will appear here."
    />

    <section v-else class="assignment-list" aria-label="Your assigned nominees">
      <article v-for="nominee in assignments" :key="String(nominee.id)" class="assignment">
        <div class="assignment__art" v-if="nominee.imageUrls.length">
          <a v-for="url in nominee.imageUrls" :key="url" :href="url" target="_blank" rel="noreferrer">
            <img :src="url" :alt="`Artwork for ${nominee.title}`" loading="lazy" />
          </a>
        </div>
        <div class="assignment__body">
          <p class="assignment__category">{{ nominee.category.name }}</p>
          <h2 class="assignment__title">{{ nominee.title }}</h2>
          <p v-if="nominee.description" class="assignment__description">{{ nominee.description }}</p>

          <template v-if="drafts[String(nominee.id)]">
            <fieldset class="editor" :disabled="season?.isVotingOpen">
              <label class="field-label" :for="`case-${nominee.id}`">Your case</label>
              <textarea
                :id="`case-${nominee.id}`"
                v-model="drafts[String(nominee.id)]!.text"
                class="field case-text"
                maxlength="500"
                rows="5"
                placeholder="Make a compelling, thoughtful case for this nominee…"
              />
              <div class="editor__meta">
                <span>Up to 500 characters</span>
                <span>{{ drafts[String(nominee.id)]!.text.length }}/500</span>
              </div>

              <div class="images">
                <div class="images__head">
                  <span class="field-label">Supporting image links</span>
                  <UiButton size="sm" variant="quiet" :disabled="season?.isVotingOpen" @click="addImage(nominee.id)">Add link</UiButton>
                </div>
                <div v-for="(url, index) in drafts[String(nominee.id)]!.imageUrls" :key="index" class="image-row">
                  <input v-model="drafts[String(nominee.id)]!.imageUrls[index]" class="field" type="url" placeholder="https://…" />
                  <UiButton size="sm" variant="quiet" :disabled="season?.isVotingOpen" @click="removeImage(nominee.id, index)">Remove</UiButton>
                </div>
              </div>
            </fieldset>
            <p v-if="saveErrors[String(nominee.id)]" class="error" role="alert">{{ saveErrors[String(nominee.id)] }}</p>
            <div class="assignment__actions">
              <span v-if="saved[String(nominee.id)]" class="saved">Case saved</span>
              <UiButton
                variant="gold"
                size="sm"
                :loading="saving[String(nominee.id)]"
                :disabled="season?.isVotingOpen"
                @click="saveCase(nominee)"
              >
                Save case
              </UiButton>
            </div>
          </template>
          <p v-else class="state">Assignment data is incomplete. Please refresh or contact an administrator.</p>
        </div>
      </article>
    </section>
  </div>
</template>

<style scoped>
.cases-view { max-width: 920px; margin: 0 auto; }
.cases-head { margin: 0 auto 2.5rem; text-align: center; max-width: 680px; }
.eyebrow { margin: 0 0 0.8rem; color: var(--champagne); font-size: 0.75rem; letter-spacing: 0.3em; }
.cases-head h1 { font-size: 3.5rem; color: var(--champagne-bright); }
.intro { margin: 1.2rem auto 0; color: var(--muted); font-size: 1rem; }
.phase { display: inline-block; margin: 1rem 0 0; color: var(--success); font-size: 0.8rem; letter-spacing: 0.08em; text-transform: uppercase; }
.phase--closed { color: var(--faint); }
.assignment-list { display: grid; gap: 1.2rem; }
.assignment { overflow: hidden; border: 1px solid var(--hairline-strong); border-radius: var(--radius-lg); background: linear-gradient(150deg, rgba(20,25,38,.85), rgba(8,10,17,.8)); }
.assignment__art { display: flex; max-height: 250px; overflow-x: auto; background: var(--void); }
.assignment__art a { flex: 1 0 35%; min-width: 220px; }
.assignment__art img { display: block; width: 100%; height: 250px; object-fit: cover; }
.assignment__body { padding: 1.5rem; }
.assignment__category { margin: 0 0 .45rem; color: var(--champagne); font-size: .72rem; letter-spacing: .2em; text-transform: uppercase; }
.assignment__title { margin: 0; font-family: var(--display); font-size: 1.7rem; letter-spacing: .04em; }
.assignment__description { max-width: 65ch; color: var(--muted); }
.editor { min-width: 0; margin: 1.4rem 0 0; padding: 0; border: 0; }
.field-label { display: block; margin-bottom: .35rem; color: var(--muted); font-size: .8rem; }
.case-text { min-height: 125px; resize: vertical; }
.editor__meta { display: flex; justify-content: space-between; margin-top: .3rem; color: var(--faint); font-size: .75rem; }
.images { margin-top: 1.1rem; }
.images__head, .image-row, .assignment__actions, .actions { display: flex; align-items: center; justify-content: space-between; gap: .6rem; }
.image-row { margin-top: .45rem; }
.image-row .field { flex: 1; }
.assignment__actions { justify-content: flex-end; margin-top: 1.1rem; }
.saved { margin-right: auto; color: var(--success); font-size: .83rem; }
.error { color: var(--danger); font-size: .85rem; }
.state { padding: 1.5rem 0; color: var(--muted); text-align: center; }
</style>