describe('buffer polyfill', () => {
  afterEach(() => {
    vi.resetModules()
  })

  it('sets window.Buffer and round-trips base64 data', async () => {
    await import('../../../src/polyfills/buffer')

    expect(window.Buffer).toBeDefined()
    expect(window.Buffer.from('a:b').toString('base64')).toBe('YTpi')
    expect(window.Buffer.from('YTpi', 'base64').toString()).toBe('a:b')
  })
})
