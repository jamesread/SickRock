import { describe, expect, it } from 'vitest'
import { filenameFromDisposition } from './download'

describe('filenameFromDisposition', () => {
  it('reads the quoted filename', () => {
    expect(filenameFromDisposition('attachment; filename="sickrock-activity-20261206-120000.zip"')).toBe('sickrock-activity-20261206-120000.zip')
  })

  it('is empty without one', () => {
    expect(filenameFromDisposition(null)).toBe('')
    expect(filenameFromDisposition('attachment')).toBe('')
  })
})
