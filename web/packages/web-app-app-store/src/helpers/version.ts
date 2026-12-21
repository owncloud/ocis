const parse = (version: string): number[] | null => {
  const match = /^v?(\d+)(?:\.(\d+))?(?:\.(\d+))?/.exec((version || '').trim())
  if (!match) {
    return null
  }
  return [match[1], match[2], match[3]].map((part) => parseInt(part || '0', 10))
}

/**
 * Returns true if `running` is lower than `required`.
 * Unknown or unparsable versions never block, the backend has the final word.
 */
export const isVersionLower = (running: string, required: string): boolean => {
  const a = parse(running)
  const b = parse(required)
  if (!a || !b || a.every((part) => part === 0)) {
    return false
  }
  for (let i = 0; i < 3; i++) {
    if (a[i] !== b[i]) {
      return a[i] < b[i]
    }
  }
  return false
}
