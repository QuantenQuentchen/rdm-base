<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import awardsApi from '../api/awards'
import StatusNote from '../components/StatusNote.vue'
import UiButton from '../components/UiButton.vue'
import type { BallotCategory, EntityId } from '../types'

type FetchStatus = 'loading' | 'ready' | 'error'

const status = ref<FetchStatus>('loading')
const error = ref<string | null>(null)
const ballot = ref<BallotCategory[]>([])
const selectedVotes = reactive<Record<string, string[]>>({})
const saving = reactive<Record<string, boolean>>({})
const voteErrors = reactive<Record<string, string | null>>({})
const confirmations = reactive<Record<string, boolean>>({})

const hasNominees = computed(() => ballot.value.some((group) => group.nominees.length > 0))
const openCategoryCount = computed(() => ballot.value.filter((group) => group.voting.isOpen).length)

function unwrapBallot(payload: unknown): BallotCategory[] {
  if (Array.isArray(payload)) return payload as BallotCategory[]
  if (!payload || typeof payload !== 'object') return []
  const record = payload as Record<string, unknown>
  if (Array.isArray(record.categories)) return record.categories as BallotCategory[]
  if (Array.isArray(record.ballot)) return record.ballot as BallotCategory[]
  if (Array.isArray(record.data)) return record.data as BallotCategory[]
  return []
}

async function loadBallot(): Promise<void> {
  status.value = 'loading'
  error.value = null
  try {
    const response = await awardsApi.getBallot()
    ballot.value = unwrapBallot(response)
    for (const group of ballot.value) {
      selectedVotes[String(group.category.id)] = group.voting.myVoteIds.map(String)
    }
    status.value = 'ready'
  } catch (cause) {
    error.value = (cause as Error).message
    status.value = 'error'
  }
}

async function vote(categoryId: EntityId): Promise<void> {
  const key = String(categoryId)
  const group = ballot.value.find((entry) => String(entry.category.id) === key)
  const nomineeIds = selectedVotes[key] ?? []
  if (!group?.voting.isOpen || nomineeIds.length === 0 || nomineeIds.length > group.voting.votesPerPerson || saving[key]) return
  saving[key] = true
  voteErrors[key] = null
  confirmations[key] = false
  try {
    await awardsApi.castVotes(categoryId, nomineeIds)
    group.voting.myVoteIds = [...nomineeIds]
    confirmations[key] = true
  } catch (cause) {
    voteErrors[key] = (cause as Error).message
  } finally {
    saving[key] = false
  }
}

function selectedVoteCount(categoryId: EntityId): number {
  return selectedVotes[String(categoryId)]?.length ?? 0
}

onMounted(() => loadBallot())
</script>

<template>
  <div class="voting-view">
    <header class="show-head">
      <p class="show-head__edition">THE FINAL BALLOT</p>
      <h1 class="display show-head__title">The Awards</h1>
      <div class="show-head__rule" aria-hidden="true" />
      <p class="show-head__lede">Every nominee has a story. Read the anonymous cases, then cast your vote for the work that moved you.</p>
      <p v-if="status === 'ready'" class="show-head__status" :class="{ 'show-head__status--closed': openCategoryCount === 0 }">
        {{ openCategoryCount ? `Voting is open in ${openCategoryCount} categor${openCategoryCount === 1 ? 'y' : 'ies'}` : 'No categories are currently accepting votes' }}
      </p>
    </header>

    <div v-if="status === 'loading'" class="loading">Preparing the ballot…</div>
    <StatusNote v-else-if="status === 'error'" tone="error" title="The ballot didn’t load" :message="error">
      <div class="note-actions"><UiButton size="sm" variant="ghost" @click="loadBallot">Try again</UiButton></div>
    </StatusNote>
    <StatusNote
      v-else-if="!hasNominees"
      title="The nominees are being prepared"
      message="The complete ballot will appear here once the nominees are announced."
    />

    <section v-else class="categories" aria-label="Current nominations and voting ballot">
      <article v-for="group in ballot" :key="String(group.category.id)" class="category">
        <header class="category__head">
          <p class="category__overline">CATEGORY {{ String(group.category.order).padStart(2, '0') }}</p>
          <h2 class="category__title">{{ group.category.name }}</h2>
          <p v-if="group.category.description" class="category__description">{{ group.category.description }}</p>
          <p class="category__phase" :class="{ 'category__phase--closed': !group.voting.isOpen }">
            Phase {{ group.voting.phase }} · {{ group.voting.isOpen ? `Choose up to ${group.voting.votesPerPerson}` : 'Voting closed' }}
          </p>
        </header>

        <div v-if="group.nominees.length === 0" class="empty">No nominees in this category.</div>
        <div v-else class="nominees">
          <article
            v-for="nominee in group.nominees"
            :key="String(nominee.id)"
            class="nominee"
            :class="{ 'nominee--excluded': group.voting.excludedNomineeIds.some((id) => String(id) === String(nominee.id)) }"
          >
            <div v-if="nominee.imageUrls.length" class="nominee__gallery">
              <a v-for="url in nominee.imageUrls" :key="url" :href="url" target="_blank" rel="noreferrer">
                <img :src="url" :alt="`Artwork for ${nominee.title}`" loading="lazy" />
              </a>
            </div>
            <div class="nominee__body">
              <div class="nominee__title-row">
                <span class="nominee__laurel" aria-hidden="true">✦</span>
                <h3 class="nominee__title">{{ nominee.title }}</h3>
                <span v-if="group.voting.excludedNomineeIds.some((id) => String(id) === String(nominee.id))" class="nominee__excluded-tag">Not in this phase</span>
              </div>
              <p v-if="nominee.description" class="nominee__description">{{ nominee.description }}</p>

              <section class="cases" :aria-label="`Anonymous cases for ${nominee.title}`">
                <h4 class="cases__title">The cases</h4>
                <p v-if="nominee.cases.length === 0" class="cases__empty">No cases have been submitted yet.</p>
                <article v-for="(entry, index) in nominee.cases" :key="String(entry.id)" class="case">
                  <p class="case__label">CASE {{ String(index + 1).padStart(2, '0') }} <span>· Anonymous</span></p>
                  <p class="case__text">{{ entry.text }}</p>
                  <div v-if="entry.imageUrls.length" class="case__images">
                    <a v-for="url in entry.imageUrls" :key="url" :href="url" target="_blank" rel="noreferrer">
                      <img :src="url" alt="Image shared with this case" loading="lazy" />
                    </a>
                  </div>
                </article>
              </section>

              <label class="choice">
                <input
                  v-model="selectedVotes[String(group.category.id)]"
                  type="checkbox"
                  :name="`vote-${group.category.id}`"
                  :value="String(nominee.id)"
                  :disabled="!group.voting.isOpen || group.voting.excludedNomineeIds.some((id) => String(id) === String(nominee.id)) || (selectedVotes[String(group.category.id)]?.length ?? 0) >= group.voting.votesPerPerson && !selectedVotes[String(group.category.id)]?.includes(String(nominee.id))"
                />
                <span>{{ group.voting.excludedNomineeIds.some((id) => String(id) === String(nominee.id)) ? 'Not eligible in this phase' : 'Select this nominee' }}</span>
              </label>
            </div>
          </article>
        </div>

        <div v-if="group.nominees.length && group.voting.isOpen" class="vote-actions">
          <span class="vote-count">{{ selectedVotes[String(group.category.id)]?.length ?? 0 }} / {{ group.voting.votesPerPerson }} selected</span>
          <span v-if="confirmations[String(group.category.id)]" class="confirmation" role="status">Your votes have been recorded.</span>
          <p v-if="voteErrors[String(group.category.id)]" class="vote-error" role="alert">{{ voteErrors[String(group.category.id)] }}</p>
          <UiButton
            variant="gold"
            :loading="saving[String(group.category.id)]"
            :disabled="selectedVoteCount(group.category.id) === 0 || selectedVoteCount(group.category.id) > group.voting.votesPerPerson"
            @click="vote(group.category.id)"
          >
            {{ group.voting.myVoteIds.length ? 'Update votes' : 'Cast votes' }}
          </UiButton>
        </div>
      </article>
    </section>
  </div>
</template>

<style scoped>
.voting-view { max-width: 1080px; margin: 0 auto; }
.show-head { padding-bottom: 3.2rem; text-align: center; }
.show-head__edition { margin: 0 0 1rem; color: var(--champagne); font-size: .75rem; letter-spacing: .38em; }
.show-head__title { font-size: 4.8rem; background: linear-gradient(175deg, #fdf6e3 8%, var(--champagne-bright) 45%, #8a6c28 100%); background-clip: text; color: transparent; }
.show-head__rule { width: min(360px, 70%); height: 1px; margin: 1.6rem auto; background: linear-gradient(90deg, transparent, var(--champagne), transparent); }
.show-head__lede { max-width: 58ch; margin: 0 auto; color: var(--muted); font-size: 1rem; }
.show-head__status { display: inline-block; margin: 1.2rem 0 0; padding: .3rem .8rem; border: 1px solid var(--champagne-dim); border-radius: 999px; color: var(--champagne-bright); font-size: .75rem; letter-spacing: .1em; text-transform: uppercase; }
.show-head__status--closed { color: var(--muted); border-color: var(--hairline-strong); }
.categories { display: grid; gap: 3rem; }
.category { padding-bottom: 2rem; border-bottom: 1px solid var(--hairline-strong); }
.category__head { margin-bottom: 1.2rem; text-align: center; }
.category__overline { margin: 0 0 .45rem; color: var(--champagne); font-size: .7rem; letter-spacing: .28em; }
.category__title { margin: 0; font-family: var(--display), serif; font-size: 1.65rem; letter-spacing: .05em; text-transform: uppercase; }
.category__description { max-width: 60ch; margin: .55rem auto 0; color: var(--faint); font-size: .9rem; }
.category__phase { display: inline-block; margin: .8rem 0 0; padding: .25rem .65rem; border: 1px solid var(--champagne-dim); border-radius: 999px; color: var(--champagne-bright); font-size: .72rem; letter-spacing: .08em; text-transform: uppercase; }
.category__phase--closed { border-color: var(--hairline-strong); color: var(--muted); }
.nominees { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 340px), 1fr)); gap: 1rem; }
.nominee { overflow: hidden; border: 1px solid var(--hairline-strong); border-radius: var(--radius-lg); background: linear-gradient(155deg, rgba(20,25,38,.78), rgba(7,9,15,.9)); }
.nominee--excluded { opacity: .48; filter: grayscale(1); }
.nominee__gallery { display: flex; max-height: 220px; overflow-x: auto; background: var(--void); }
.nominee__gallery a { flex: 1 0 45%; min-width: 180px; }
.nominee__gallery img { display: block; width: 100%; height: 220px; object-fit: cover; }
.nominee__body { padding: 1.2rem; }
.nominee__title-row { display: flex; align-items: flex-start; gap: .65rem; }
.nominee__laurel { color: var(--champagne); font-size: 1.1rem; }
.nominee__title { margin: 0; font-family: var(--display), serif; font-size: 1.3rem; letter-spacing: .04em; }
.nominee__excluded-tag { margin-left: auto; padding: .2rem .45rem; border: 1px solid var(--hairline-strong); border-radius: 999px; color: var(--muted); font-size: .62rem; white-space: nowrap; }
.nominee__description { margin: .55rem 0 1rem; color: var(--muted); font-size: .9rem; }
.cases { margin-top: 1.1rem; }
.cases__title { margin: 0 0 .6rem; color: var(--champagne-bright); font-family: var(--display), serif; font-size: .78rem; letter-spacing: .16em; text-transform: uppercase; }
.cases__empty { margin: 0; color: var(--faint); font-size: .86rem; }
.case { margin-top: .55rem; padding: .8rem; border-left: 2px solid var(--champagne-dim); background: rgba(4,5,10,.5); }
.case__label { margin: 0; color: var(--champagne); font-size: .66rem; letter-spacing: .12em; }
.case__label span { color: var(--faint); }
.case__text { margin: .4rem 0 0; white-space: pre-wrap; color: var(--platinum); font-size: .9rem; }
.case__images { display: flex; gap: .4rem; margin-top: .6rem; overflow-x: auto; }
.case__images img { width: 88px; height: 64px; object-fit: cover; border-radius: var(--radius); }
.choice { display: flex; align-items: center; gap: .55rem; margin-top: 1rem; color: var(--muted); font-size: .85rem; cursor: pointer; }
.choice input { accent-color: var(--champagne); }
.choice input:disabled { cursor: not-allowed; }
.vote-actions { display: flex; align-items: center; justify-content: flex-end; gap: 1rem; margin-top: 1rem; }
.vote-count { margin-right: auto; color: var(--muted); font-size: .8rem; }
.confirmation { margin-right: auto; color: var(--success); font-size: .85rem; }
.vote-error { margin-right: auto; color: var(--danger); font-size: .85rem; }
.loading, .empty { padding: 1.5rem 0; color: var(--muted); text-align: center; }
.note-actions { display: flex; justify-content: flex-end; }
@media (max-width: 600px) { .show-head__title { font-size: 3.2rem; } .vote-actions { align-items: flex-start; flex-wrap: wrap; } }
</style>