import ItemFilterInline from '../../../../src/components/Filters/ItemFilterInline.vue'
import { InlineFilterOption } from '../../../../src/components/Filters/types'
import {
  defaultComponentMocks,
  defaultPlugins,
  mount,
  PartialComponentProps
} from '../../../../src/testing'
import { queryItemAsString } from '../../../../src/composables/appDefaults'
import { mock } from 'vitest-mock-extended'

vi.mock('../../../../src/composables/appDefaults', () => ({
  appDefaults: vi.fn(),
  queryItemAsString: vi.fn()
}))

const selectors = {
  filterOption: '.item-inline-filter-option',
  filterOptionLabel: '.item-inline-filter-option-label',
  selectedOptionLabel: '.item-inline-filter-option-selected .item-inline-filter-option-label'
}

describe('ItemFilterInline', () => {
  const filterOptions = [
    mock<InlineFilterOption>({ name: 'filter1', label: 'filter1' }),
    mock<InlineFilterOption>({ name: 'filter2', label: 'filter2' })
  ]

  it('renders all given options', () => {
    const { wrapper } = getWrapper({ props: { filterOptions } })
    expect(wrapper.findAll(selectors.filterOption).length).toBe(filterOptions.length)
    expect(wrapper.findAll(selectors.filterOption).at(0).text()).toEqual(filterOptions[0].label)
    expect(wrapper.findAll(selectors.filterOption).at(1).text()).toEqual(filterOptions[1].label)
  })
  it('emits the "toggleFilter"-event on click on an option', async () => {
    const { wrapper } = getWrapper({ props: { filterOptions } })
    await wrapper.find(selectors.filterOption).trigger('click')
    expect(wrapper.emitted('toggleFilter').length).toBeGreaterThan(0)
  })
  describe('radio group', () => {
    const threeOptions = [
      mock<InlineFilterOption>({ name: 'filter1', label: 'filter1' }),
      mock<InlineFilterOption>({ name: 'filter2', label: 'filter2' }),
      mock<InlineFilterOption>({ name: 'filter3', label: 'filter3' })
    ]
    const getOptions = (wrapper: ReturnType<typeof getWrapper>['wrapper']) =>
      wrapper.findAll(selectors.filterOption)

    it('sets the group label if given', () => {
      const { wrapper } = getWrapper({ props: { filterOptions, filterLabel: 'Visibility' } })
      expect(wrapper.find('[role="radiogroup"]').attributes('aria-label')).toBe('Visibility')
    })
    it('makes only the checked option focusable', () => {
      const { wrapper } = getWrapper({ props: { filterOptions: threeOptions } })
      const options = getOptions(wrapper)
      expect(options.map((o) => o.attributes('aria-checked'))).toEqual(['true', 'false', 'false'])
      expect(options.map((o) => o.attributes('tabindex'))).toEqual(['0', '-1', '-1'])
    })
    it.each([
      { key: 'ArrowRight', from: 0, to: 1 },
      { key: 'ArrowDown', from: 0, to: 1 },
      { key: 'ArrowRight', from: 2, to: 0 },
      { key: 'ArrowLeft', from: 0, to: 2 },
      { key: 'ArrowUp', from: 1, to: 0 },
      { key: 'Home', from: 2, to: 0 },
      { key: 'End', from: 0, to: 2 }
    ])('selects the next option on $key (from $from to $to)', async ({ key, from, to }) => {
      const { wrapper } = getWrapper({ props: { filterOptions: threeOptions } })
      await getOptions(wrapper)[from].trigger('keydown', { key })
      const options = getOptions(wrapper)
      expect(options[to].attributes('aria-checked')).toBe('true')
      expect(options[to].attributes('tabindex')).toBe('0')
      expect(wrapper.emitted('toggleFilter').at(-1)).toEqual([threeOptions[to]])
    })
    it.each([' ', 'Enter'])('selects the focused option on "%s"', async (key) => {
      const { wrapper } = getWrapper({ props: { filterOptions: threeOptions } })
      await getOptions(wrapper)[2].trigger('keydown', { key })
      expect(getOptions(wrapper)[2].attributes('aria-checked')).toBe('true')
    })
    it('ignores other keys', async () => {
      const { wrapper } = getWrapper({ props: { filterOptions: threeOptions } })
      await getOptions(wrapper)[0].trigger('keydown', { key: 'a' })
      expect(wrapper.emitted('toggleFilter')).toBeUndefined()
    })
  })
  describe('route query', () => {
    it('sets the active option as query param', async () => {
      const { wrapper, mocks } = getWrapper({ props: { filterOptions } })
      expect(mocks.$router.push).not.toHaveBeenCalled()
      await wrapper.find(selectors.filterOption).trigger('click')
      expect(mocks.$router.push).toHaveBeenCalledWith(
        expect.objectContaining({
          query: expect.objectContaining({ [(wrapper.vm as any).queryParam]: 'filter1' })
        })
      )
    })
    it('sets the active optin initially when given via query param', async () => {
      const initialQuery = filterOptions[1].name
      const { wrapper } = getWrapper({ initialQuery, props: { filterOptions } })
      await wrapper.vm.$nextTick()
      expect(wrapper.find(selectors.selectedOptionLabel).text()).toEqual(initialQuery)
    })
  })
})

function getWrapper({
  props = {},
  initialQuery = ''
}: {
  props?: PartialComponentProps<typeof ItemFilterInline>
  initialQuery?: string
} = {}) {
  vi.mocked(queryItemAsString).mockImplementation(() => initialQuery)
  const mocks = defaultComponentMocks()
  return {
    mocks,
    wrapper: mount(ItemFilterInline, {
      props: {
        filterName: 'InlineFilter',
        filterOptions: [],
        ...props
      },
      global: {
        plugins: [...defaultPlugins()],
        mocks,
        provide: mocks
      }
    })
  }
}
