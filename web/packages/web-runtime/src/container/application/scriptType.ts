/**
 * Returns true if the application script at the given path is an ES module.
 * Query and hash are ignored, the server appends a version query to bust the browser cache.
 */
export const isModuleScript = (applicationPath: string): boolean => {
  const pathname = applicationPath.split(/[?#]/)[0]
  return pathname.endsWith('.mjs') || pathname.endsWith('.ts')
}
