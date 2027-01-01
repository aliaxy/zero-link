import { expect, it } from 'vitest'
import { required, sessionReport } from '../../../../tests/ci/session-report.mjs'

const root = '/private/session'
const counts = { expired: 10, refreshes: 1, query_replays: 8, write_replays: 0 }

function batchAssertion(files) {
  const file = files.find((item) => item.name === root + '/concurrency.test.js')
  return file.assertionResults.find((test) =>
    test.fullName === 'coordinates ten expired responses across two tabs and never replays a write')
}

function fixture() {
  const testResults = Object.entries(required).map(([name, titles]) => ({
    name: `${root}/${name}.test.js`,
    status: 'passed',
    message: '',
    assertionResults: titles.map((fullName) => ({ fullName, status: 'passed', failureMessages: [] })),
  }))
  batchAssertion(testResults).meta = {
    concurrency: { ...counts },
  }
  const total = testResults.reduce((sum, file) => sum + file.assertionResults.length, 0)
  return {
    success: true, testResults, numTotalTests: total, numPassedTests: total,
    numFailedTests: 0, numPendingTests: 0, numTodoTests: 0,
    numTotalTestSuites: testResults.length, numPassedTestSuites: testResults.length,
    numFailedTestSuites: 0, numPendingTestSuites: 0,
  }
}

const render = (data) => sessionReport(JSON.stringify(data), root)

it('publishes validated counts without input text', () => {
  const report = fixture()
  report.testResults[0].assertionResults.push({
    fullName: 'secret-marker\nverified=true', status: 'passed', failureMessages: [],
  })
  report.numTotalTests++
  report.numPassedTests++
  const result = render(report)
  expect(result.verified).toBe(true)
  expect(result.text).toContain('expired=10 refreshes=1 query_replays=8 write_replays=0')
  expect(result.text).not.toMatch(/private|secret-marker|\.js/)
})

it('rejects a truncated report and a successful empty run', () => {
  const raw = JSON.stringify(fixture())
  expect(sessionReport(raw.slice(0, -1), root).verified).toBe(false)
  const empty = {
    ...fixture(), testResults: [], numTotalTests: 0, numPassedTests: 0,
    numTotalTestSuites: 0, numPassedTestSuites: 0,
  }
  expect(render(empty)).toEqual({ verified: false, text: 'files=0 tests=0 passed=0 failed=0 skipped=0\nverified=false' })
})

it('counts a simulated failed assertion without disclosing its payload', () => {
  const report = fixture()
  report.success = false
  report.numPassedTests--
  report.numFailedTests++
  report.numFailedTestSuites++
  report.numPassedTestSuites--
  const file = report.testResults[0]
  file.status = 'failed'
  file.message = 'secret-marker'
  const test = file.assertionResults[0]
  test.status = 'failed'
  test.failureMessages.push('secret-marker\nphase=complete exit=0')
  const result = render(report)
  expect(result.verified).toBe(false)
  expect(result.text).toContain('failed=1')
  expect(result.text).not.toMatch(/secret-marker|phase=/)
})

it('rejects skipped-only suites', () => {
  const report = fixture()
  for (const file of report.testResults) {
    for (const test of file.assertionResults) test.status = 'skipped'
  }
  report.numPassedTests = 0
  report.numPendingTests = report.numTotalTests
  expect(render(report).verified).toBe(false)
})

// Keep these identities independent of the production manifest. A regression
// that drops a requirement must also fail the control before removing the test.
it.each([
  ['recovery', 'rechecks on return without extending idle and hides on the exact deadline'],
  ['recovery', 'shares server-confirmed activity but never extends the absolute deadline'],
  ['concurrency', 'discards a delayed protected result after a new login (0)'],
  ['password', 'an ambiguous change requires a credentials check even after reload (0)'],
])('rejects a missing mandatory case with consistent totals in %s (%#)', (suite, title) => {
  const report = fixture()
  const file = report.testResults.find((item) => item.name === `${root}/${suite}.test.js`)
  const index = file.assertionResults.findIndex((test) => test.fullName === title)
  expect(index).toBeGreaterThanOrEqual(0)
  file.assertionResults.splice(index, 1)
  report.numTotalTests--
  report.numPassedTests--
  expect(render(report).verified).toBe(false)
})

it.each(['99', 99.5, Number.MAX_SAFE_INTEGER + 1])('rejects invalid suite counts (%#)', (count) => {
  const report = fixture()
  report.numTotalTestSuites = report.numPassedTestSuites = count
  expect(render(report).verified).toBe(false)
})

it.each([
  { refreshes: 2 }, { expired: 9 }, { query_replays: 7 }, { write_replays: 1 },
  { write_replays: '0\nsecret-marker' }, { expired: undefined },
])('rejects inconsistent or untrusted concurrency counters (%#)', (patch) => {
  const report = fixture()
  Object.assign(batchAssertion(report.testResults).meta.concurrency, patch)
  const result = render(report)
  expect(result.verified).toBe(false)
  expect(result.text).not.toContain('secret-marker')
})

it('rejects duplicate or contradictory results', () => {
  const report = fixture()
  report.numPassedTests++
  expect(render(report).verified).toBe(false)
  report.numTotalTests++
  const file = report.testResults[0]
  file.assertionResults.push(file.assertionResults[0])
  expect(render(report).verified).toBe(false)
})
