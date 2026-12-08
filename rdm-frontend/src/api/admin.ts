import api, { ApiError } from './client'
import config from '../config'
import type {
  AdminStatusResponse,
  AdminCategoryVotingState,
  Category,
  CategoryInput,
  CategoryUpsertRequest,
  CategoryDeletionRequest,
  CategoryNominationStatus,
  EntityId,
  StartVotingPhaseInput,
  Nominee,
  NomineeInput,
  NomineeUpsertRequest,
  ListPayload,
  NominationSuggestionRich,
  ViewAllSuggestionsResponse,
} from '../types'

/**
 * Whether the current user is an admin. Never throws — a failed or
 * unreachable check just means "not an admin", which is the safe answer.
 * The backend is the actual gate; this only decides what the UI shows.
 */
export async function checkIsAdmin(): Promise<boolean> {
  if (config.debug.forceAdmin) return true
  try {
    const result = await api.get<AdminStatusResponse>(config.endpoints.adminCheck)
    console.log("Admin check result: ", result)
    console.log("typeof:", typeof result)
    console.log("stringified:", JSON.stringify(result))
    console.log("Admin status: ", result.isAdmin)
    return result?.isAdmin
  } catch (error) {
    console.error("Error during admin check: ", error)
    if (error instanceof ApiError) return false
    throw error
  }
}

export const adminApi = {
  /** Every suggestion across every user, with the submitter attached. */
  async listAllSuggestions(): Promise<NominationSuggestionRich[]> {
    const result = await api.get<ViewAllSuggestionsResponse | NominationSuggestionRich[]>(
      config.endpoints.adminViewSuggestions,
    )
    return Array.isArray(result) ? result : (result?.suggestions ?? [])
  },

  /** `id: null` creates a new category; a given id updates that one. */
  upsertCategory(id: EntityId | null, category: CategoryInput) {
    const body: CategoryUpsertRequest = { id, category }
    return api.post<void>(config.endpoints.adminUpsertCategory, body)
  },

  deleteCategory(id: EntityId) {
    const body: CategoryDeletionRequest = { id }
    return api.post<void>(config.endpoints.adminDeleteCategory, body)
  },

  listNominees(categoryId: EntityId) {
    return api.get<ListPayload<Nominee>>(config.endpoints.adminNominees, { query: { categoryId } })
  },

  upsertNominee(id: EntityId | null, nominee: NomineeInput) {
    const body: NomineeUpsertRequest = { id, nominee }
    return api.post<void>(config.endpoints.adminUpsertNominee, body)
  },

  deleteNominee(id: EntityId) {
    return api.del<void>(config.endpoints.adminDeleteNominee, { query: { id } })
  },

  setCategoryNominationOpen(categoryId: EntityId, isNominationOpen: boolean) {
    return api.patch<CategoryNominationStatus>(
      config.endpoints.adminCategoryNominationState(categoryId),
      { isNominationOpen },
    )
  },

  resetCategoryState(categoryId: EntityId) {
    return api.post<void>(config.endpoints.adminCategoryReset(categoryId))
  },

  getCategoryVoting(categoryId: EntityId) {
    return api.get<AdminCategoryVotingState>(config.endpoints.adminCategoryVoting(categoryId))
  },

  startVotingPhase(categoryId: EntityId, phase: StartVotingPhaseInput) {
    return api.post<AdminCategoryVotingState>(config.endpoints.adminVotingPhases(categoryId), phase)
  },

  endVotingPhase(categoryId: EntityId) {
    return api.patch<AdminCategoryVotingState>(config.endpoints.adminCurrentVotingPhase(categoryId), { isOpen: false })
  },
}

export default adminApi

export type { Category }
