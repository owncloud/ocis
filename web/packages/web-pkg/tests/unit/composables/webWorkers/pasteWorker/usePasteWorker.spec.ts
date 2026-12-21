import { unref } from 'vue'
import { mock } from 'vitest-mock-extended'
import {
  type WebWorker,
  type WebWorkersStore,
  usePasteWorker,
  useWebWorkersStore
} from '../../../../../src/composables'
import type { TransferData } from '../../../../../src/helpers/resource/conflictHandling'
import type { ClientService, LoadingService } from '../../../../../src/services'
import { getComposableWrapper } from '../../../../../src/testing'

describe('usePasteWorker', () => {
  describe('method "startWorker"', () => {
    it('creates a worker instance and starts loading task', () => {
      getWrapper({
        setup: ({ startWorker }, { webWorkersStore, mocks }) => {
          startWorker([mock<TransferData>()], () => undefined)
          expect(vi.mocked(webWorkersStore.createWorker)).toHaveBeenCalled()
          expect((mocks.$loadingService as LoadingService).addTask).toHaveBeenCalledTimes(1)
        }
      })
    })

    it('passes what the worker reports about a failed resource on', () => {
      const callback = vi.fn()
      getWrapper({
        setup: ({ startWorker }, { workerMock }) => {
          startWorker([mock<TransferData>()], callback)
          unref(workerMock.worker).onmessage({
            data: JSON.stringify({
              successful: [],
              failed: [
                {
                  resourceName: 'a (1)',
                  originalName: 'a',
                  isFolder: true,
                  message: 'Insufficient Storage',
                  statusCode: 507,
                  xReqId: 'req-1'
                }
              ]
            })
          } as MessageEvent)
        }
      })

      expect(callback).toHaveBeenCalledWith({
        successful: [],
        failed: [
          expect.objectContaining({
            resourceName: 'a (1)',
            originalName: 'a',
            isFolder: true,
            error: expect.objectContaining({ statusCode: 507 })
          })
        ]
      })
    })

    it('terminates the worker and reports the error when the worker fails', () => {
      const callback = vi.fn()
      const onError = vi.fn()
      const error = new Error('boom')
      getWrapper({
        setup: ({ startWorker }, { webWorkersStore, workerMock }) => {
          startWorker([mock<TransferData>()], callback, onError)
          unref(workerMock.worker).onerror({ error } as ErrorEvent)
          expect(webWorkersStore.terminateWorker).toHaveBeenCalledWith(workerMock.id)
        }
      })

      expect(onError).toHaveBeenCalledWith(error)
      expect(callback).not.toHaveBeenCalled()
    })

    it('falls back to the event message when the worker error carries none', () => {
      const onError = vi.fn()
      getWrapper({
        setup: ({ startWorker }, { workerMock }) => {
          startWorker([mock<TransferData>()], vi.fn(), onError)
          unref(workerMock.worker).onerror({ message: 'script error' } as ErrorEvent)
        }
      })

      expect(onError).toHaveBeenCalledWith(new Error('script error'))
    })

    it('reports an error when the worker result cannot be read', () => {
      const onError = vi.fn()
      getWrapper({
        setup: ({ startWorker }, { webWorkersStore, workerMock }) => {
          startWorker([mock<TransferData>()], vi.fn(), onError)
          unref(workerMock.worker).onmessageerror({} as MessageEvent)
          expect(webWorkersStore.terminateWorker).toHaveBeenCalledWith(workerMock.id)
        }
      })

      expect(onError).toHaveBeenCalledWith(expect.any(Error))
    })
  })
})

function getWrapper({
  setup
}: {
  setup: (
    instance: ReturnType<typeof usePasteWorker>,
    {
      webWorkersStore
    }: { webWorkersStore: WebWorkersStore; workerMock: WebWorker; mocks: Record<string, unknown> }
  ) => void
}) {
  const mocks = { $loadingService: mock<LoadingService>(), $clientService: mock<ClientService>() }
  return {
    wrapper: getComposableWrapper(
      () => {
        const instance = usePasteWorker()

        const webWorkersStore = useWebWorkersStore()
        const workerMock = mock<WebWorker>()
        vi.mocked(webWorkersStore.createWorker).mockReturnValue(workerMock)

        setup(instance, { webWorkersStore, workerMock, mocks })
      },
      { mocks, provide: mocks }
    )
  }
}
