import { ApiError, type HttpMethod } from '../api/client'
import config from '../config'
import { mockCategories, mockCases, mockNominees, mockSuggestions, mockUser } from './fixtures'
import type {
  AssignedNominee,
  AdminCategoryVotingState,
  BallotCategory,
  Category,
  CategoryNominationStatus,
  CategoryInput,
  EntityId,
  NominationCase,
  NominationStatus,
  Nominee,
  NomineeInput,
  NominationSuggestionRich,
  StartVotingPhaseInput,
  Suggestion,
} from '../types'

/**
 * A tiny in-memory stand-in for the backend, used when `debug.useMockApi` is
 * on. Saves persist for the life of the tab. There's no token here — the
 * real backend authenticates via an HttpOnly cookie the client never sees,
 * so this just tracks a `signedIn` boolean instead, flipped by whichever
 * flow is standing in for login (see `stores/session.ts`).
 *
 * Routes are matched against `config.endpoints`, not hardcoded strings, so
 * this stays in sync automatically if a path there gets corrected.
 */

const LATENCY_MS = 320
const wait = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms))

let signedIn = false
let suggestions: Suggestion[] = mockSuggestions.map((item) => ({ ...item }))
let categories: Category[] = mockCategories.map((item) => ({ ...item }))
let nominees: Nominee[] = mockNominees.map((item) => ({ ...item, imageUrls: [...item.imageUrls], assignedUserIds: [...item.assignedUserIds] }))
interface StoredCase extends NominationCase { userId: string }
let nominationCases: StoredCase[] = mockCases.map((item) => ({ ...item, imageUrls: [...item.imageUrls], userId: mockUser.id }))
let season: NominationStatus = { isVotingOpen: false }
let categoryNominationStatuses: Record<string, CategoryNominationStatus> = {}
let votes: Record<string, string[]> = {}
let votingPhases: Record<string, AdminCategoryVotingState> = {}
let suggestionIdSeed = 1000
let categoryIdSeed = 1000
let nomineeIdSeed = 1000
let caseIdSeed = 1000

function categoryVotingState(categoryId: EntityId): AdminCategoryVotingState {
  const key = String(categoryId)
  const saved = votingPhases[key] ?? {
    categoryId,
    phase: 0,
    isOpen: false,
    votesPerPerson: 1,
    excludedNomineeIds: [],
    votesCast: 0,
    nomineeVoteCounts: {},
  }
  const nomineeVoteCounts: Record<string, number> = {}
  nominees
    .filter((nominee) => String(nominee.categoryId) === key)
    .forEach((nominee) => { nomineeVoteCounts[String(nominee.id)] = 0 })
  for (const nomineeId of votes[key] ?? []) {
    nomineeVoteCounts[nomineeId] = (nomineeVoteCounts[nomineeId] ?? 0) + 1
  }
  return {
    ...saved,
    excludedNomineeIds: [...saved.excludedNomineeIds],
    votesCast: (votes[key] ?? []).length,
    nomineeVoteCounts,
  }
}

function categoryNominationStatus(categoryId: EntityId): CategoryNominationStatus {
  const category = categories.find((item) => String(item.id) === String(categoryId))
  if (!category) throw new ApiError('Category not found.', { status: 404 })
  return categoryNominationStatuses[String(category.id)] ?? {
    categoryId: category.id,
    isNominationOpen: category.locked !== true,
  }
}

function updateVotingSeasonState(): void {
  season = { ...season, isVotingOpen: Object.values(votingPhases).some((phase) => phase.phase > 0) }
}

export function mockSignIn(): void {
  signedIn = true
}

export function mockSignOut(): void {
  signedIn = false
}

export interface MockRequest {
  method: HttpMethod
  body?: unknown
  query?: Record<string, string | number | boolean | null | undefined>
  auth?: boolean
}

function requireAuth(req: MockRequest): void {
  if (req.auth !== false && !signedIn) {
    throw new ApiError('Your session has expired. Sign in again.', { status: 401 })
  }
}

function requireAdmin(): void {
  if (!config.debug.forceAdmin) throw new ApiError('This area is limited to administrators.', { status: 403 })
}

function escapeRegex(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
}

function saveSuggestions(categoryId: EntityId, body: unknown): Suggestion[] {
  const incoming = (body as { suggestions?: { id?: EntityId; text?: string }[] } | undefined)?.suggestions ?? []
  const now = new Date().toISOString()

  const saved: Suggestion[] = incoming
    .map((entry) => ({
      id: entry.id ?? `sg_${suggestionIdSeed++}`,
      categoryId,
      text: (entry.text ?? '').trim(),
      updatedAt: now,
    }))
    .filter((entry) => entry.text.length > 0)

  suggestions = [...suggestions.filter((item) => String(item.categoryId) !== String(categoryId)), ...saved]
  return saved
}

/** Resolves the same shapes the real endpoints return. */
export async function mockRequest<T>(path: string, req: MockRequest): Promise<T> {
  await wait(LATENCY_MS)
  const route = `${req.method} ${path}`

  if (route === `GET ${config.endpoints.session}`) {
    requireAuth(req)
    return { user: mockUser } as T
  }

  if (route === `POST ${config.endpoints.logout}`) {
    mockSignOut()
    return null as T
  }

  if (route === `GET ${config.endpoints.adminCheck}`) {
    requireAuth(req)
    return { isAdmin: config.debug.forceAdmin } as T
  }

  if (route === `GET ${config.endpoints.nominationStatus}`) {
    requireAuth(req)
    return { ...season } as T
  }

  if (route === `GET ${config.endpoints.categories}`) {
    requireAuth(req)
    return categories.map((item) => ({ ...item })) as T
  }

  const categoryNominationPath = config.endpoints.categoryNominationStatus('__category_id__')
  const [categoryNominationPrefix = '', categoryNominationSuffix = ''] = categoryNominationPath.split('__category_id__')
  const categoryNominationMatch = new RegExp(`^GET ${escapeRegex(categoryNominationPrefix)}([^/]+)${escapeRegex(categoryNominationSuffix)}$`).exec(route)
  if (categoryNominationMatch) {
    requireAuth(req)
    return categoryNominationStatus(decodeURIComponent(categoryNominationMatch[1] ?? '')) as T
  }

  if (route === `GET ${config.endpoints.mySuggestions}`) {
    requireAuth(req)
    return suggestions.map((item) => ({ ...item })) as T
  }

  if (route === `GET ${config.endpoints.assignedNominees}`) {
    requireAuth(req)
    const assignments: AssignedNominee[] = []
    for (const nominee of nominees.filter((item) => item.assignedUserIds.includes(mockUser.id))) {
      const category = categories.find((item) => String(item.id) === String(nominee.categoryId))
      if (!category) continue
      const storedCase = nominationCases.find(
        (entry) => String(entry.nomineeId) === String(nominee.id) && entry.userId === mockUser.id,
      )
      const myCase = storedCase
        ? { id: storedCase.id, nomineeId: storedCase.nomineeId, text: storedCase.text, imageUrls: [...storedCase.imageUrls] }
        : null
      const { assignedUserIds: _assignedUserIds, ...assignedNominee } = nominee
      assignments.push({ ...assignedNominee, category: { ...category }, myCase })
    }
    return { assignments } as T
  }

  if (route === `GET ${config.endpoints.ballot}`) {
    requireAuth(req)
    const ballot: BallotCategory[] = categories.map((category) => {
      const voting = categoryVotingState(category.id)
      const categoryNominees = nominees
        .filter((nominee) => String(nominee.categoryId) === String(category.id))
        .map((nominee) => {
          const { assignedUserIds: _assignedUserIds, ...publicNominee } = nominee
          return {
            ...publicNominee,
            imageUrls: [...nominee.imageUrls],
            cases: nominationCases
              .filter((entry) => String(entry.nomineeId) === String(nominee.id))
              .map(({ userId: _userId, ...entry }) => ({ ...entry, imageUrls: [...entry.imageUrls] })),
          }
        })
      return {
        category: { ...category },
        nominees: categoryNominees,
        voting: {
          phase: voting.phase,
          isOpen: voting.isOpen,
          votesPerPerson: voting.votesPerPerson,
          excludedNomineeIds: voting.excludedNomineeIds,
          myVoteIds: [...(votes[String(category.id)] ?? [])],
        },
      }
    })
    return { categories: ballot } as T
  }

  const adminVotingPath = config.endpoints.adminCategoryVoting('__category_id__')
  const [adminVotingPrefix = '', adminVotingSuffix = ''] = adminVotingPath.split('__category_id__')
  const adminVotingMatch = new RegExp(`^GET ${escapeRegex(adminVotingPrefix)}([^/]+)${escapeRegex(adminVotingSuffix)}$`).exec(route)
  if (adminVotingMatch) {
    requireAuth(req)
    requireAdmin()
    const categoryId = decodeURIComponent(adminVotingMatch[1] ?? '')
    const category = categories.find((item) => String(item.id) === categoryId)
    if (!category) throw new ApiError('Category not found.', { status: 404 })
    return categoryVotingState(category.id) as T
  }

  const phaseCollectionPath = config.endpoints.adminVotingPhases('__category_id__')
  const [phaseCollectionPrefix = '', phaseCollectionSuffix = ''] = phaseCollectionPath.split('__category_id__')
  const phaseCollectionMatch = new RegExp(`^POST ${escapeRegex(phaseCollectionPrefix)}([^/]+)${escapeRegex(phaseCollectionSuffix)}$`).exec(route)
  if (phaseCollectionMatch) {
    requireAuth(req)
    requireAdmin()
    const categoryId = decodeURIComponent(phaseCollectionMatch[1] ?? '')
    const category = categories.find((item) => String(item.id) === categoryId)
    if (!category) throw new ApiError('Category not found.', { status: 404 })
    const payload = req.body as Partial<StartVotingPhaseInput> | undefined
    const excludedIds = Array.isArray(payload?.excludedNomineeIds) ? payload.excludedNomineeIds.map(String) : []
    const categoryNominees = nominees.filter((nominee) => String(nominee.categoryId) === categoryId)
    const nomineeIds = new Set(categoryNominees.map((nominee) => String(nominee.id)))
    if (excludedIds.some((id) => !nomineeIds.has(id))) throw new ApiError('Excluded nominees must belong to this category.', { status: 400 })
    const uniqueExcludedIds = [...new Set(excludedIds)]
    const eligibleCount = categoryNominees.length - uniqueExcludedIds.length
    const votesPerPerson = Number(payload?.votesPerPerson)
    if (!Number.isInteger(votesPerPerson) || votesPerPerson < 1 || votesPerPerson > eligibleCount) {
      throw new ApiError(`votesPerPerson must be between 1 and ${eligibleCount}.`, { status: 400 })
    }
    const previousPhase = categoryVotingState(category.id)
    if (previousPhase.isOpen) throw new ApiError('End the current voting phase before starting another.', { status: 409 })
    votingPhases[categoryId] = {
      categoryId: category.id,
      phase: previousPhase.phase + 1,
      isOpen: true,
      votesPerPerson,
      excludedNomineeIds: uniqueExcludedIds,
      votesCast: 0,
      nomineeVoteCounts: {},
    }
    votes[categoryId] = []
    categoryNominationStatuses[categoryId] = { categoryId: category.id, isNominationOpen: false }
    updateVotingSeasonState()
    return categoryVotingState(category.id) as T
  }

  const currentPhasePath = config.endpoints.adminCurrentVotingPhase('__category_id__')
  const [currentPhasePrefix = '', currentPhaseSuffix = ''] = currentPhasePath.split('__category_id__')
  const currentPhaseMatch = new RegExp(`^PATCH ${escapeRegex(currentPhasePrefix)}([^/]+)${escapeRegex(currentPhaseSuffix)}$`).exec(route)
  if (currentPhaseMatch) {
    requireAuth(req)
    requireAdmin()
    const categoryId = decodeURIComponent(currentPhaseMatch[1] ?? '')
    const currentPhase = categoryVotingState(categoryId)
    if (!currentPhase.isOpen) throw new ApiError('There is no open voting phase for this category.', { status: 409 })
    votingPhases[categoryId] = { ...currentPhase, isOpen: false }
    updateVotingSeasonState()
    return categoryVotingState(categoryId) as T
  }

  const categoryResetPath = config.endpoints.adminCategoryReset('__category_id__')
  const [categoryResetPrefix = '', categoryResetSuffix = ''] = categoryResetPath.split('__category_id__')
  const categoryResetMatch = new RegExp(`^POST ${escapeRegex(categoryResetPrefix)}([^/]+)${escapeRegex(categoryResetSuffix)}$`).exec(route)
  if (categoryResetMatch) {
    requireAuth(req)
    requireAdmin()
    const categoryId = decodeURIComponent(categoryResetMatch[1] ?? '')
    const category = categories.find((item) => String(item.id) === categoryId)
    if (!category) throw new ApiError('Category not found.', { status: 404 })
    delete votingPhases[categoryId]
    delete votes[categoryId]
    categoryNominationStatuses[categoryId] = { categoryId: category.id, isNominationOpen: category.locked !== true }
    updateVotingSeasonState()
    return null as T
  }

  const categorySuggestionsMatch = new RegExp(
    `^GET ${escapeRegex(config.endpoints.categories)}/([^/]+)/suggestions$`,
  ).exec(route)
  if (categorySuggestionsMatch) {
    requireAuth(req)
    const categoryId = decodeURIComponent(categorySuggestionsMatch[1] ?? '')
    const category = categories.find((item) => String(item.id) === categoryId)
    if (!category) throw new ApiError('That category no longer exists.', { status: 404 })

    return {
      suggestions: suggestions
        .filter((item) => String(item.categoryId) === categoryId)
        .map((suggestion) => ({ suggestion: { ...suggestion }, user: mockUser })),
    } as T
  }

  if (route === `GET ${config.endpoints.adminViewSuggestions}`) {
    requireAuth(req)
    const rich: NominationSuggestionRich[] = suggestions.map((suggestion) => ({
      suggestion: { ...suggestion },
      user: mockUser,
    }))
    return { suggestions: rich } as T
  }

  if (route === `GET ${config.endpoints.adminNominees}`) {
    requireAuth(req)
    requireAdmin()
    const categoryId = String(req.query?.categoryId ?? '')
    return {
      nominees: nominees.filter((nominee) => String(nominee.categoryId) === categoryId).map((nominee) => ({ ...nominee })),
    } as T
  }

  const adminCategoryNominationPath = config.endpoints.adminCategoryNominationState('__category_id__')
  const [adminCategoryNominationPrefix = '', adminCategoryNominationSuffix = ''] = adminCategoryNominationPath.split('__category_id__')
  const adminCategoryNominationMatch = new RegExp(`^PATCH ${escapeRegex(adminCategoryNominationPrefix)}([^/]+)${escapeRegex(adminCategoryNominationSuffix)}$`).exec(route)
  if (adminCategoryNominationMatch) {
    requireAuth(req)
    requireAdmin()
    const isNominationOpen = (req.body as { isNominationOpen?: unknown } | undefined)?.isNominationOpen
    if (typeof isNominationOpen !== 'boolean') throw new ApiError('isNominationOpen must be a boolean.', { status: 400 })
    const categoryId = decodeURIComponent(adminCategoryNominationMatch[1] ?? '')
    const category = categories.find((item) => String(item.id) === categoryId)
    if (!category) throw new ApiError('Category not found.', { status: 404 })
    if (isNominationOpen && categoryVotingState(category.id).phase > 0) {
      throw new ApiError('Nomination collection cannot reopen after voting has started.', { status: 409 })
    }
    const updated = { categoryId: category.id, isNominationOpen: isNominationOpen && category.locked !== true }
    categoryNominationStatuses[categoryId] = updated
    return { ...updated } as T
  }

  if (route === `POST ${config.endpoints.adminUpsertNominee}`) {
    requireAuth(req)
    requireAdmin()
    const payload = req.body as { id?: EntityId | null; nominee?: NomineeInput } | undefined
    if (!payload?.nominee || !payload.nominee.title?.trim()) throw new ApiError('A nominee title is required.', { status: 400 })
    if (!categories.some((category) => String(category.id) === String(payload.nominee?.categoryId))) {
      throw new ApiError('Category not found.', { status: 404 })
    }
    const nominee: Nominee = {
      ...payload.nominee,
      title: payload.nominee.title.trim(),
      description: payload.nominee.description.trim(),
      imageUrls: payload.nominee.imageUrls.map((url) => url.trim()).filter(Boolean),
      assignedUserIds: [...new Set(payload.nominee.assignedUserIds.map(String))],
      id: payload.id ?? `nom_${nomineeIdSeed++}`,
    }
    const index = nominees.findIndex((item) => String(item.id) === String(payload.id))
    if (payload.id !== null && payload.id !== undefined) {
      if (index === -1) throw new ApiError('Nominee not found.', { status: 404 })
      nominees[index] = nominee
    } else {
      nominees = [...nominees, nominee]
    }
    return null as T
  }

  if (route === `DELETE ${config.endpoints.adminDeleteNominee}`) {
    requireAuth(req)
    requireAdmin()
    const id = String(req.query?.id ?? '')
    nominees = nominees.filter((nominee) => String(nominee.id) !== id)
    nominationCases = nominationCases.filter((entry) => String(entry.nomineeId) !== id)
    for (const [categoryId, phase] of Object.entries(votingPhases)) {
      phase.excludedNomineeIds = phase.excludedNomineeIds.filter((nomineeId) => String(nomineeId) !== id)
      votes[categoryId] = (votes[categoryId] ?? []).filter((nomineeId) => nomineeId !== id)
    }
    return null as T
  }

  if (route === `POST ${config.endpoints.adminUpsertCategory}`) {
    requireAuth(req)
    const payload = req.body as { id: EntityId | null; category: CategoryInput } | undefined
    if (!payload) throw new ApiError('Missing request body.', { status: 400 })

    if (payload.id !== null && payload.id !== undefined) {
      const idx = categories.findIndex((c) => String(c.id) === String(payload.id))
      if (idx === -1) throw new ApiError('Category not found.', { status: 404 })
      categories[idx] = { ...payload.category, id: payload.id }
    } else {
      categories = [...categories, { ...payload.category, id: `cat_${categoryIdSeed++}` }]
    }
    return null as T
  }

  if (route === `POST ${config.endpoints.adminDeleteCategory}`) {
    requireAuth(req)
    const payload = req.body as { id: EntityId } | undefined
    if (!payload) throw new ApiError('Missing request body.', { status: 400 })
    categories = categories.filter((c) => String(c.id) !== String(payload.id))
    delete votingPhases[String(payload.id)]
    delete votes[String(payload.id)]
    updateVotingSeasonState()
    return null as T
  }

  const saveMatch = new RegExp(`^PUT ${escapeRegex(config.endpoints.categories)}/([^/]+)/suggestions$`).exec(route)
  if (saveMatch) {
    requireAuth(req)
    // @ts-ignore
    const categoryId = decodeURIComponent(saveMatch[1])
    const category = categories.find((item) => String(item.id) === categoryId)
    if (!category) throw new ApiError('That category no longer exists.', { status: 404 })
    if (category.locked || !categoryNominationStatus(category.id).isNominationOpen) throw new ApiError('Nomination collection is closed.', { status: 409 })
    return saveSuggestions(category.id, req.body) as T
  }

  const casePath = config.endpoints.nomineeCase('__nominee_id__')
  const [casePathPrefix = '', casePathSuffix = ''] = casePath.split('__nominee_id__')
  const saveCaseMatch = new RegExp(`^PUT ${escapeRegex(casePathPrefix)}([^/]+)${escapeRegex(casePathSuffix)}$`).exec(route)
  if (saveCaseMatch) {
    requireAuth(req)
    const nomineeId = decodeURIComponent(saveCaseMatch[1] ?? '')
    const nominee = nominees.find((item) => String(item.id) === nomineeId)
    if (!nominee || !nominee.assignedUserIds.includes(mockUser.id)) {
      throw new ApiError('You are not assigned to make a case for this nominee.', { status: 403 })
    }
    if (season.isVotingOpen) throw new ApiError('Cases are closed once voting begins.', { status: 409 })
    const payload = req.body as { text?: unknown; imageUrls?: unknown } | undefined
    const text = typeof payload?.text === 'string' ? payload.text.trim() : ''
    const imageUrls = Array.isArray(payload?.imageUrls) ? payload.imageUrls.map(String) : []
    if (!text || text.length > 500) throw new ApiError('A case must contain 1–500 characters.', { status: 400 })
    const existing = nominationCases.find((entry) => String(entry.nomineeId) === nomineeId && entry.userId === mockUser.id)
    const saved: StoredCase = {
      id: existing?.id ?? `case_${caseIdSeed++}`,
      nomineeId: nominee.id,
      text,
      imageUrls,
      userId: mockUser.id,
    }
    nominationCases = [...nominationCases.filter((entry) => !(String(entry.nomineeId) === nomineeId && entry.userId === mockUser.id)), saved]
    return null as T
  }

  const voteMatch = new RegExp(`^PUT ${escapeRegex(config.endpoints.categories)}/([^/]+)/votes$`).exec(route)
  if (voteMatch) {
    requireAuth(req)
    const categoryId = decodeURIComponent(voteMatch[1] ?? '')
    const phase = categoryVotingState(categoryId)
    if (!phase.isOpen) throw new ApiError('Voting is not open for this category.', { status: 409 })
    const nomineeIds = (req.body as { nomineeIds?: EntityId[] } | undefined)?.nomineeIds?.map(String)
    if (!nomineeIds?.length || nomineeIds.length > phase.votesPerPerson) {
      throw new ApiError(`Choose between 1 and ${phase.votesPerPerson} nominees.`, { status: 400 })
    }
    if (new Set(nomineeIds).size !== nomineeIds.length) throw new ApiError('A nominee may only be selected once.', { status: 400 })
    const eligibleIds = new Set(
      nominees
        .filter((nominee) => String(nominee.categoryId) === categoryId && !phase.excludedNomineeIds.some((id) => String(id) === String(nominee.id)))
        .map((nominee) => String(nominee.id)),
    )
    if (nomineeIds.some((id) => !eligibleIds.has(id))) {
      throw new ApiError('Every selected nominee must be eligible in this category phase.', { status: 400 })
    }
    votes[categoryId] = nomineeIds
    return null as T
  }

  throw new ApiError(`No mock handler for ${route}.`, { status: 404 })
}

/** Handy from the console: `__resetMockData()` */
export function resetMockData(): void {
  suggestions = mockSuggestions.map((item) => ({ ...item }))
  categories = mockCategories.map((item) => ({ ...item }))
  nominees = mockNominees.map((item) => ({ ...item, imageUrls: [...item.imageUrls], assignedUserIds: [...item.assignedUserIds] }))
  nominationCases = mockCases.map((item) => ({ ...item, imageUrls: [...item.imageUrls], userId: mockUser.id }))
   season = { isVotingOpen: false }
   categoryNominationStatuses = {}
  votes = {}
  votingPhases = {}
}
