import { mock, mockDeep } from 'vitest-mock-extended'
import { Resource } from '@ownclouders/web-client'
import {
  ConflictDialog,
  ResolveConflict,
  ResolveStrategy
} from '../../../../../src/helpers/resource'
import { useModals } from '../../../../../src/composables/piniaStores'
import { setActivePinia } from 'pinia'
import { createMockStore } from '../../../../../src/testing'

const getConflictDialogInstance = () => {
  return new ConflictDialog(vi.fn(), vi.fn())
}

describe('conflict dialog', () => {
  describe('method "resolveAllConflicts"', () => {
    it('should return the resolved conflicts including the resource(s) and the strategy', async () => {
      const conflictDialog = getConflictDialogInstance()
      const strategy = mockDeep<ResolveConflict>()
      conflictDialog.resolveFileExists = vi.fn().mockImplementation(() => ({
        strategy,
        doForAllConflicts: false
      }))
      const resource = mock<Resource>({ name: 'someFile.txt' })
      const targetFolder = mock<Resource>({ path: '/' })
      const targetFolderResources = [mock<Resource>({ path: '/someFile.txt' })]
      const resolvedConflicts = await conflictDialog.resolveAllConflicts(
        [resource],
        targetFolder,
        targetFolderResources
      )

      expect(resolvedConflicts.length).toBe(1)
      expect(resolvedConflicts[0].resource).toEqual(resource)
      expect(resolvedConflicts[0].strategy).toEqual(strategy)
    })
  })
  describe('method "resolveFileExists"', () => {
    it('skips the conflict when Escape dismisses the modal', async () => {
      setActivePinia(createMockStore())
      const result = getConflictDialogInstance().resolveFileExists(mock<Resource>(), 2)
      vi.mocked(useModals().dispatchModal).mock.calls[0][0].onCancel()
      await expect(result).resolves.toEqual({
        strategy: ResolveStrategy.SKIP,
        doForAllConflicts: false
      })
    })

    it('should create the modal in the end', () => {
      setActivePinia(createMockStore())
      const { dispatchModal } = useModals()
      const conflictDialog = getConflictDialogInstance()
      conflictDialog.resolveFileExists(mock<Resource>(), 2, true)
      expect(dispatchModal).toHaveBeenCalledTimes(1)
    })
  })
})
