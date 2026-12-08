<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { adminApi } from '../api/admin'
import awardsApi from '../api/awards'
import StatusNote from './StatusNote.vue'
import UiButton from './UiButton.vue'
import type { AdminCategoryVotingState, Category, CategoryNominationStatus, EntityId, Nominee, NomineeInput, NominationSuggestionRich } from '../types'

type FetchStatus = 'idle' | 'loading' | 'ready' | 'error'

const props = defineProps<{ categories: Category[] }>()
const selectedCategoryId = ref('')
const nominees = ref<Nominee[]>([])
const suggestions = ref<NominationSuggestionRich[]>([])
const listStatus = ref<FetchStatus>('idle')
const listError = ref<string | null>(null)
const writerPoolCategoryId = ref('')
const categoryNominationStatus = ref<CategoryNominationStatus | null>(null)
const nominationBusy = ref(false)
const nominationError = ref<string | null>(null)
const phaseError = ref<string | null>(null)
const categoryVoting = ref<AdminCategoryVotingState | null>(null)
const votesPerPersonDraft = ref(1)
const excludedNomineeIds = ref<string[]>([])
const votingPhaseBusy = ref(false)
const resetBusy = ref(false)
const formOpen = ref(false)
const formBusy = ref(false)
const formError = ref<string | null>(null)
const editingId = ref<EntityId | null>(null)
const deletingId = ref<EntityId | null>(null)
const draft = reactive<NomineeInput>({
  categoryId: '',
  title: '',
  description: '',
  imageUrls: [''],
  assignedUserIds: [],
})

const selectedCategory = computed(() => props.categories.find((category) => String(category.id) === selectedCategoryId.value))
const eligibleNomineeCount = computed(() => nominees.value.filter((nominee) => !excludedNomineeIds.value.includes(String(nominee.id))).length)
const writers = computed(() => {
  const entries = new Map<string, { id: string; name: string; suggestions: string[] }>()
  for (const row of suggestions.value) {
    const id = String(row.user.id)
    const name = row.user.displayName || row.user.username || 'Unnamed user'
    const entry = entries.get(id) ?? { id, name, suggestions: [] }
    if (!entry.suggestions.includes(row.suggestion.text)) entry.suggestions.push(row.suggestion.text)
    entries.set(id, entry)
  }
  return [...entries.values()]
})

let categoryLoadSequence = 0

function unwrap<T>(payload: unknown, key: string): T[] {
  if (Array.isArray(payload)) return payload as T[]
  if (!payload || typeof payload !== 'object') return []
  const record = payload as Record<string, unknown>
  if (Array.isArray(record[key])) return record[key] as T[]
  if (Array.isArray(record.data)) return record.data as T[]
  return []
}

async function loadCategoryData(): Promise<void> {
  if (!selectedCategory.value) return
  const categoryId = selectedCategory.value.id
  const categoryKey = String(categoryId)
  const sequence = ++categoryLoadSequence
  listStatus.value = 'loading'
  listError.value = null
  categoryNominationStatus.value = null
  categoryVoting.value = null
  suggestions.value = []
  writerPoolCategoryId.value = ''
  try {
    const [nomineePayload, allSuggestions, votingState, nominationState] = await Promise.all([
      adminApi.listNominees(categoryId),
      adminApi.listAllSuggestions(),
      adminApi.getCategoryVoting(categoryId),
      awardsApi.getCategoryNominationStatus(categoryId),
    ])
    if (sequence !== categoryLoadSequence || categoryKey !== selectedCategoryId.value) return
    nominees.value = unwrap<Nominee>(nomineePayload, 'nominees')
    suggestions.value = allSuggestions.filter((row) => String(row.suggestion.categoryId) === categoryKey)
    writerPoolCategoryId.value = categoryKey
    categoryVoting.value = votingState
    categoryNominationStatus.value = nominationState
    votesPerPersonDraft.value = votingState.votesPerPerson || 1
    excludedNomineeIds.value = votingState.excludedNomineeIds.map(String)
    listStatus.value = 'ready'
  } catch (cause) {
    if (sequence !== categoryLoadSequence) return
    listError.value = (cause as Error).message
    listStatus.value = 'error'
  }
}

watch(
  () => props.categories,
  (categories) => {
    if (!categories.length) return
    if (!categories.some((category) => String(category.id) === selectedCategoryId.value)) {
      selectedCategoryId.value = String(categories[0]?.id ?? '')
    }
  },
  { immediate: true },
)

watch(selectedCategoryId, () => {
  if (selectedCategoryId.value) void loadCategoryData()
})

function resetDraft(): void {
  draft.categoryId = selectedCategory.value?.id ?? ''
  draft.title = ''
  draft.description = ''
  draft.imageUrls = ['']
  draft.assignedUserIds = []
}

function createNominee(): void {
  if (!selectedCategory.value || listStatus.value !== 'ready' || writerPoolCategoryId.value !== selectedCategoryId.value) return
  editingId.value = null
  formError.value = null
  resetDraft()
  formOpen.value = true
}

function editNominee(nominee: Nominee): void {
  editingId.value = nominee.id
  formError.value = null
  draft.categoryId = nominee.categoryId
  draft.title = nominee.title
  draft.description = nominee.description
  draft.imageUrls = nominee.imageUrls.length ? [...nominee.imageUrls] : ['']
  draft.assignedUserIds = [...nominee.assignedUserIds]
  formOpen.value = true
}

function addImage(): void {
  draft.imageUrls.push('')
}

function removeImage(index: number): void {
  draft.imageUrls.splice(index, 1)
  if (!draft.imageUrls.length) draft.imageUrls.push('')
}

function toggleWriter(id: string): void {
  const index = draft.assignedUserIds.indexOf(id)
  if (index === -1) draft.assignedUserIds.push(id)
  else draft.assignedUserIds.splice(index, 1)
}

function validImageUrls(urls: string[]): boolean {
  return urls.every((value) => {
    if (!value) return true
    try {
      const url = new URL(value)
      return url.protocol === 'http:' || url.protocol === 'https:'
    } catch {
      return false
    }
  })
}

async function saveNominee(): Promise<void> {
  if (!draft.title.trim()) {
    formError.value = 'A nominee title is required.'
    return
  }
  const imageUrls = draft.imageUrls.map((url) => url.trim()).filter(Boolean)
  if (!validImageUrls(imageUrls)) {
    formError.value = 'Each image must use a valid http or https link.'
    return
  }
  formBusy.value = true
  formError.value = null
  try {
    await adminApi.upsertNominee(editingId.value, {
      categoryId: draft.categoryId,
      title: draft.title.trim(),
      description: draft.description.trim(),
      imageUrls,
      assignedUserIds: [...draft.assignedUserIds],
    })
    formOpen.value = false
    await loadCategoryData()
  } catch (cause) {
    formError.value = (cause as Error).message
  } finally {
    formBusy.value = false
  }
}

async function deleteNominee(nominee: Nominee): Promise<void> {
  if (!window.confirm(`Remove "${nominee.title}" from the ballot?`)) return
  deletingId.value = nominee.id
  try {
    await adminApi.deleteNominee(nominee.id)
    await loadCategoryData()
  } catch (cause) {
    listError.value = (cause as Error).message
    listStatus.value = 'error'
  } finally {
    deletingId.value = null
  }
}

async function updateNominationOpen(value: boolean): Promise<void> {
  const category = selectedCategory.value
  if (!category) return
  const categoryId = category.id
  nominationBusy.value = true
  nominationError.value = null
  try {
    const updatedState = await adminApi.setCategoryNominationOpen(categoryId, value)
    if (String(categoryId) === selectedCategoryId.value) categoryNominationStatus.value = updatedState
  } catch (cause) {
    nominationError.value = (cause as Error).message
  } finally {
    nominationBusy.value = false
  }
}

function toggleExcludedNominee(nomineeId: EntityId): void {
  const key = String(nomineeId)
  const index = excludedNomineeIds.value.indexOf(key)
  if (index === -1) excludedNomineeIds.value.push(key)
  else excludedNomineeIds.value.splice(index, 1)
}

async function endVotingPhase(): Promise<void> {
  if (!selectedCategory.value || !categoryVoting.value) return
  votingPhaseBusy.value = true
  phaseError.value = null
  try {
    categoryVoting.value = await adminApi.endVotingPhase(selectedCategory.value.id)
  } catch (cause) {
    phaseError.value = (cause as Error).message
  } finally {
    votingPhaseBusy.value = false
  }
}

async function resetCategoryState(): Promise<void> {
  const category = selectedCategory.value
  if (!category || !window.confirm(`Reset ${category.name}? This removes all voting phases and votes, and reopens nomination collection. Nominees, assignments, cases, and suggestions will be kept.`)) return
  resetBusy.value = true
  phaseError.value = null
  try {
    await adminApi.resetCategoryState(category.id)
    await loadCategoryData()
  } catch (cause) {
    phaseError.value = (cause as Error).message
  } finally {
    resetBusy.value = false
  }
}

async function startVotingPhase(): Promise<void> {
  if (!selectedCategory.value) return
  if (!Number.isInteger(votesPerPersonDraft.value) || votesPerPersonDraft.value < 1 || votesPerPersonDraft.value > eligibleNomineeCount.value) {
    phaseError.value = `Enter between 1 and ${eligibleNomineeCount.value} votes per person, based on the nominees included in this phase.`
    return
  }
  votingPhaseBusy.value = true
  phaseError.value = null
  try {
    categoryVoting.value = await adminApi.startVotingPhase(selectedCategory.value.id, {
      votesPerPerson: votesPerPersonDraft.value,
      excludedNomineeIds: [...excludedNomineeIds.value],
    })
    votesPerPersonDraft.value = categoryVoting.value.votesPerPerson
    excludedNomineeIds.value = categoryVoting.value.excludedNomineeIds.map(String)
  } catch (cause) {
    phaseError.value = (cause as Error).message
  } finally {
    votingPhaseBusy.value = false
  }
}

</script>

<template>
  <section class="nominees-admin">
    <div class="nominees-panel">
      <div class="section-head">
        <div>
          <h2 class="section-title">Nominees by category</h2>
          <p class="section-hint">Build the ballot and assign case writers from previous suggestion submitters.</p>
        </div>
        <div class="panel-actions">
          <select v-model="selectedCategoryId" class="field category-select" aria-label="Nominee category">
            <option v-for="category in categories" :key="String(category.id)" :value="String(category.id)">{{ category.name }}</option>
          </select>
          <UiButton variant="gold" size="sm" :disabled="!selectedCategory || listStatus !== 'ready'" :loading="listStatus === 'loading'" @click="createNominee">New nominee</UiButton>
        </div>
      </div>

      <div v-if="selectedCategory" class="phase-panel">
        <div class="section-head">
          <div>
            <h2 class="section-title">{{ selectedCategory.name }} nomination collection</h2>
            <p class="section-hint">Collection opens and closes independently for each category.</p>
          </div>
          <UiButton variant="quiet" size="sm" :disabled="listStatus === 'loading'" @click="loadCategoryData">Refresh category</UiButton>
        </div>
        <p v-if="listStatus === 'loading' && !categoryNominationStatus" class="loading">Loading category controls…</p>
        <div v-else-if="categoryNominationStatus" class="phase-controls">
          <div class="phase-control">
            <div>
              <strong>Suggestion collection</strong>
              <p>{{ categoryNominationStatus.isNominationOpen ? 'Open — users may edit nominations in this category.' : 'Closed — nominations in this category are immutable.' }}</p>
            </div>
            <UiButton
              :variant="categoryNominationStatus.isNominationOpen ? 'danger' : 'ghost'"
              size="sm"
              :loading="nominationBusy"
              @click="updateNominationOpen(!categoryNominationStatus.isNominationOpen)"
            >
              {{ categoryNominationStatus.isNominationOpen ? 'Stop collection' : 'Reopen collection' }}
            </UiButton>
          </div>
        </div>
        <StatusNote v-if="nominationError" tone="error" title="Category collection update failed" :message="nominationError" />
      </div>

      <section v-if="selectedCategory && categoryVoting" class="category-voting">
        <div class="phase-summary">
          <div>
            <h3>Voting phase {{ categoryVoting.phase || 'not started' }}</h3>
            <p>
              {{ categoryVoting.isOpen ? `Open · ${categoryVoting.votesPerPerson} vote${categoryVoting.votesPerPerson === 1 ? '' : 's'} per person` : 'Closed' }}
              · {{ categoryVoting.votesCast }} total vote{{ categoryVoting.votesCast === 1 ? '' : 's' }} cast in this phase
            </p>
          </div>
          <div class="panel-actions">
            <UiButton variant="quiet" size="sm" :disabled="listStatus === 'loading' || resetBusy" @click="loadCategoryData">Refresh totals</UiButton>
            <UiButton variant="danger" size="sm" :disabled="votingPhaseBusy || listStatus === 'loading'" :loading="resetBusy" @click="resetCategoryState">Reset category</UiButton>
            <UiButton
              v-if="categoryVoting.isOpen"
              variant="danger"
              size="sm"
              :disabled="resetBusy"
              :loading="votingPhaseBusy"
              @click="endVotingPhase"
            >
              End phase {{ categoryVoting.phase }}
            </UiButton>
          </div>
        </div>
        <template v-if="!categoryVoting.isOpen">
          <label class="phase-vote-limit">
            <span>Votes allowed per person</span>
            <input v-model.number="votesPerPersonDraft" class="field" type="number" min="1" :max="Math.max(eligibleNomineeCount, 1)" />
          </label>
          <fieldset class="excluded-nominees" :disabled="votingPhaseBusy || resetBusy">
            <legend>Exclude nominees from this phase</legend>
            <label v-for="nominee in nominees" :key="String(nominee.id)" class="excluded-nominee">
              <input
                type="checkbox"
                :checked="excludedNomineeIds.includes(String(nominee.id))"
                @change="toggleExcludedNominee(nominee.id)"
              />
              <span>{{ nominee.title }}</span>
            </label>
            <p v-if="nominees.length === 0" class="section-hint">Add nominees before starting a voting phase.</p>
          </fieldset>
          <div class="phase-start">
            <p class="section-hint">Excluded nominees remain visible on the ballot but cannot receive votes.</p>
            <UiButton
              variant="gold"
              size="sm"
              :disabled="eligibleNomineeCount === 0 || votingPhaseBusy || resetBusy"
              :loading="votingPhaseBusy"
              @click="startVotingPhase"
            >
              Start phase {{ categoryVoting.phase + 1 }}
            </UiButton>
          </div>
        </template>
        <StatusNote v-if="phaseError" tone="error" title="Category state update failed" :message="phaseError" />
      </section>

      <p v-if="listStatus === 'loading'" class="loading">Loading nominees and suggestion pool…</p>
      <StatusNote v-else-if="listStatus === 'error'" tone="error" title="Couldn’t load category data" :message="listError">
        <div class="retry"><UiButton size="sm" variant="ghost" @click="loadCategoryData">Try again</UiButton></div>
      </StatusNote>
      <p v-else-if="!selectedCategory" class="empty">Create a category before adding nominees.</p>
      <p v-else-if="nominees.length === 0" class="empty">No nominees in {{ selectedCategory.name }} yet.</p>

      <div v-else class="nominee-list">
        <article v-for="nominee in nominees" :key="String(nominee.id)" class="nominee-row">
          <div class="nominee-row__images">
            <img v-for="url in nominee.imageUrls" :key="url" :src="url" :alt="`Artwork for ${nominee.title}`" loading="lazy" />
          </div>
          <div class="nominee-row__copy">
            <h3>{{ nominee.title }}</h3>
            <p v-if="nominee.description">{{ nominee.description }}</p>
            <span class="writers-count">{{ nominee.assignedUserIds.length }} assigned case writer{{ nominee.assignedUserIds.length === 1 ? '' : 's' }}</span>
            <span class="writers-count">{{ categoryVoting?.nomineeVoteCounts[String(nominee.id)] ?? 0 }} vote{{ (categoryVoting?.nomineeVoteCounts[String(nominee.id)] ?? 0) === 1 ? '' : 's' }} in current phase</span>
          </div>
          <div class="row-actions">
            <UiButton variant="quiet" size="sm" @click="editNominee(nominee)">Edit</UiButton>
            <UiButton variant="danger" size="sm" :loading="deletingId === nominee.id" @click="deleteNominee(nominee)">Remove</UiButton>
          </div>
        </article>
      </div>

      <div v-if="formOpen" class="form-panel">
        <h3 class="form-title">{{ editingId !== null ? 'Edit nominee' : 'New nominee' }}</h3>
        <div class="form-grid">
          <label class="form-field form-field--wide">
            <span class="form-label">Title of the work to be voted on</span>
            <input v-model="draft.title" class="field" type="text" maxlength="180" placeholder="The work or person nominated" />
          </label>
          <label class="form-field form-field--wide">
            <span class="form-label">Short admin description</span>
            <textarea v-model="draft.description" class="field description" rows="3" maxlength="500" placeholder="A concise description for the ballot" />
          </label>
          <div class="form-field form-field--wide">
            <div class="images-head"><span class="form-label">Nominee image links</span><UiButton variant="quiet" size="sm" @click="addImage">Add image</UiButton></div>
            <div v-for="index in draft.imageUrls.length" :key="index" class="image-input">
              <input v-model="draft.imageUrls[index - 1]" class="field" type="url" placeholder="https://…" />
              <UiButton variant="quiet" size="sm" @click="removeImage(index - 1)">Remove</UiButton>
            </div>
          </div>
          <fieldset class="writers form-field form-field--wide">
            <legend class="form-label">Assign case writers from {{ selectedCategory?.name ?? 'this category' }} suggestion submitters</legend>
            <p v-if="!writers.length" class="empty writers-empty">No previous submitters in this category are available.</p>
            <label v-for="writer in writers" :key="writer.id" class="writer">
              <input
                type="checkbox"
                :checked="draft.assignedUserIds.includes(writer.id)"
                @change="toggleWriter(writer.id)"
              />
              <span><strong>{{ writer.name }}</strong><small>{{ writer.suggestions.join(' · ') }}</small></span>
            </label>
          </fieldset>
        </div>
        <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
        <div class="form-actions">
          <UiButton variant="quiet" size="sm" :disabled="formBusy" @click="formOpen = false">Cancel</UiButton>
          <UiButton variant="gold" size="sm" :loading="formBusy" @click="saveNominee">Save nominee</UiButton>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.nominees-admin { display: grid; gap: 1.5rem; }
.phase-panel, .nominees-panel { display: grid; gap: 1rem; }
.phase-panel { padding: 1rem; border: 1px solid var(--hairline); border-radius: var(--radius); }
.section-head, .phase-control, .panel-actions, .row-actions, .form-actions, .images-head, .image-input, .retry { display: flex; align-items: center; justify-content: space-between; gap: .75rem; }
.section-title { margin: 0; font-size: 1rem; font-weight: 600; }
.section-hint { margin: .2rem 0 0; color: var(--faint); font-size: .8rem; }
.phase-controls { display: grid; }
.phase-control { padding: .8rem 0; border-top: 1px solid var(--hairline); }
.phase-control strong { font-size: .9rem; }
.phase-control p { margin: .15rem 0 0; color: var(--muted); font-size: .8rem; }
.category-voting { display: grid; gap: .8rem; padding: 1rem; border: 1px solid var(--hairline); border-radius: var(--radius); }
.phase-summary, .phase-start { display: flex; align-items: center; justify-content: space-between; gap: .8rem; }
.phase-summary h3 { margin: 0; font-size: .9rem; }
.phase-summary p { margin: .2rem 0 0; color: var(--muted); font-size: .8rem; }
.phase-vote-limit { display: flex; align-items: center; gap: .75rem; color: var(--muted); font-size: .82rem; }
.phase-vote-limit .field { width: 6rem; }
.excluded-nominees { display: flex; flex-wrap: wrap; gap: .5rem 1rem; margin: 0; padding: .7rem; border: 1px solid var(--hairline); border-radius: var(--radius); }
.excluded-nominees legend { padding: 0 .3rem; color: var(--muted); font-size: .78rem; }
.excluded-nominee { display: flex; align-items: center; gap: .4rem; font-size: .8rem; }
.excluded-nominee input { accent-color: var(--spotlight); }
.phase-start .section-hint { margin: 0; }
.category-select { min-width: 220px; }
.loading, .empty { margin: 0; padding: 1rem; color: var(--faint); text-align: center; }
.nominee-list { display: grid; gap: .55rem; }
.nominee-row { display: flex; align-items: center; gap: 1rem; padding: .7rem; border: 1px solid var(--hairline); border-radius: var(--radius); }
.nominee-row__images { display: flex; gap: .25rem; flex: none; }
.nominee-row__images img { width: 64px; height: 48px; object-fit: cover; border-radius: var(--radius); }
.nominee-row__copy { flex: 1; min-width: 0; }
.nominee-row__copy h3 { margin: 0; font-size: .9rem; }
.nominee-row__copy p { margin: .15rem 0; color: var(--muted); font-size: .8rem; }
.writers-count { color: var(--faint); font-size: .72rem; }
.form-panel { padding: 1rem; border: 1px solid var(--hairline-strong); border-radius: var(--radius); background: rgba(110,134,255,.025); }
.form-title { margin: 0 0 .9rem; font-size: .95rem; }
.form-grid { display: grid; grid-template-columns: 1fr 1fr; gap: .8rem; }
.form-field { display: grid; gap: .3rem; min-width: 0; }
.form-field--wide { grid-column: 1 / -1; }
.form-label { color: var(--muted); font-size: .78rem; }
.description { resize: vertical; }
.images-head { margin-bottom: .35rem; }
.image-input { margin-top: .4rem; }
.image-input .field { flex: 1; }
.writers { max-height: 260px; overflow-y: auto; margin: 0; padding: .7rem; border: 1px solid var(--hairline); border-radius: var(--radius); }
.writer { display: flex; align-items: flex-start; gap: .6rem; padding: .5rem 0; border-top: 1px solid var(--hairline); cursor: pointer; }
.writer:first-of-type { margin-top: .3rem; }
.writer input { margin-top: .3rem; accent-color: var(--spotlight); }
.writer span { display: grid; }
.writer strong { font-size: .83rem; font-weight: 500; }
.writer small { color: var(--faint); font-size: .73rem; }
.writers-empty { padding: .5rem; }
.form-error { color: var(--danger); font-size: .83rem; }
.form-actions { justify-content: flex-end; margin-top: 1rem; }
.retry { justify-content: flex-end; }
@media (max-width: 720px) { .section-head, .nominee-row, .phase-summary, .phase-start { align-items: flex-start; flex-direction: column; } .panel-actions { width: 100%; } .category-select { min-width: 0; flex: 1; } .form-grid { grid-template-columns: 1fr; } }
</style>