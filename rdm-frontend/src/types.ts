/** Everything the backend hands us, in one place. */

/**
 * Category/suggestion ids may be numeric (Go int64) or string, depending on
 * the entity. Kept intentionally loose — always compare/key by `String(id)`
 * so the frontend doesn't care which one a given backend table actually uses.
 */
export type EntityId = string | number

export interface User {
  id: string
  displayName: string
  username?: string | null
  avatarUrl?: string | null
  roles?: string[]
}

/** The admin endpoints return the same shape under a different Go type name
 *  (`UserReply`). Kept as a separate alias so a future divergence doesn't
 *  silently break both call sites at once. */
export type UserReply = User

export interface Category {
  id: EntityId
  name: string
  order: number
    /** Optional longer description, shown when the panel is open. */
  description?: string
  /** One line of "what counts" guidance, shown when the panel is open. */
  criteria?: string
  /** Submissions closed — entries become read-only. */
  locked?: boolean
  /** Per-user cap for this category; overrides the app default. */
  maxSuggestions?: number
}

/** What the admin category form sends — no `id`, that's tracked separately
 *  by the upsert wrapper (`null` means "create"). */
export type CategoryInput = Omit<Category, 'id'>

export interface Suggestion {
  id: EntityId
  categoryId: EntityId
  text: string
  updatedAt?: string
}

export interface SuggestionReorderRequest {
  order: Map<EntityId, number>
}

/** A row in the editor. `id` is null until the backend assigns one. */
export interface SuggestionDraft {
  id: EntityId | null
  text: string
}

export interface NominationStatus {
  isVotingOpen: boolean
  /** Retained for compatibility with the earlier season-wide status response. */
  isNominationOpen?: boolean
}

export interface CategoryNominationStatus {
  categoryId: EntityId
  isNominationOpen: boolean
}

export interface NomineeInput {
  categoryId: EntityId
  title: string
  description: string
  imageUrls: string[]
  assignedUserIds: string[]
}

export interface Nominee extends NomineeInput {
  id: EntityId
}

export interface NominationCaseInput {
  text: string
  imageUrls: string[]
}

export interface NominationCase extends NominationCaseInput {
  id: EntityId
  nomineeId: EntityId
}

export interface AssignedNominee extends Omit<Nominee, 'assignedUserIds'> {
  category: Category
  myCase?: NominationCase | null
}

export interface BallotNominee extends Omit<Nominee, 'assignedUserIds'> {
  cases: NominationCase[]
}

export interface CategoryVotingPhase {
  phase: number
  isOpen: boolean
  votesPerPerson: number
  excludedNomineeIds: EntityId[]
  myVoteIds: EntityId[]
}

export interface AdminCategoryVotingState extends Omit<CategoryVotingPhase, 'myVoteIds'> {
  categoryId: EntityId
  votesCast: number
  nomineeVoteCounts: Record<string, number>
}

export interface StartVotingPhaseInput {
  votesPerPerson: number
  excludedNomineeIds: EntityId[]
}

export interface BallotCategory {
  category: Category
  nominees: BallotNominee[]
  voting: CategoryVotingPhase
}

/* --- response envelopes ------------------------------------------------- */

export interface SessionResponse {
  user: User
}

export interface AdminStatusResponse {
  isAdmin: boolean
}

/** List endpoints may return a bare array or a wrapped object. */
export type ListPayload<T> = T[] | { data?: T[]; [key: string]: unknown }

/* --- admin --------------------------------------------------------------- */

export interface NominationSuggestionRich {
  suggestion: Suggestion
  user: UserReply
}

export interface ViewAllSuggestionsResponse {
  suggestions: NominationSuggestionRich[]
}

export interface CategorySuggestionsResponse {
  suggestions: NominationSuggestionRich[]
}

export interface CategoryUpsertRequest {
  /** null creates a new category; an id updates that one. */
  id: EntityId | null
  category: CategoryInput
}

export interface CategoryDeletionRequest {
  id: EntityId
}

export interface NomineeUpsertRequest {
  id: EntityId | null
  nominee: NomineeInput
}
