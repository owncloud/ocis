import { isModuleScript } from '../../../../src/container/application/scriptType'

describe('isModuleScript', () => {
  it.each([
    ['https://host/assets/apps/foo/foo.mjs', true],
    ['https://host/assets/apps/foo/foo.mjs?v=1.2.0', true],
    ['https://host/assets/apps/foo/foo.ts#x', true],
    ['https://host/assets/apps/foo/foo.js', false],
    ['https://host/assets/apps/foo/foo.js?v=1.mjs', false]
  ])('%s → %s', (path, expected) => {
    expect(isModuleScript(path)).toBe(expected)
  })
})
