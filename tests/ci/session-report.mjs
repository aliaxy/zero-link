import { appendFileSync, readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

// Match complete Vitest identities, never a substring of test output.
const batch = 'coordinates ten expired responses across two tabs and never replays a write'
export const required = {
  contract: ['uses the shared HTTP contract for login and rotation'],
  concurrency: [
    batch,
    'discards a delayed protected result after a new login (0)',
    'an authoritative revocation defeats an already-committed rotation delivered late',
    'uses the new generation on a late 401 and stops after one retry',
    'locks both tabs during refresh and never broadcasts its late credential after logout',
    'does not repeat a consumed rotation if the peer result never arrives',
  ],
  login: ['submits the real form once, clears a rejected password and allows a corrected login'],
  'password-dialog': ['keeps the session on a wrong password and never includes credentials in feedback'],
  password: [
    'sends one foreground PATCH and ends the login in every tab and on reload',
    'an ambiguous change requires a credentials check even after reload (0)',
    'ignores delayed refresh broadcasts and activity after a password change',
    'renews only after releasing the lock on access expiry and never repeats the PATCH',
  ],
  recovery: [
    'restores from a cookie without credentials in storage or a foreground signal',
    'rechecks on return without extending idle and hides on the exact deadline',
    'shares server-confirmed activity but never extends the absolute deadline',
    'rejects a malformed login result (0)',
    'rejects a malformed login result (8)',
    'never refreshes a login error 401 INVALID_CREDENTIALS',
    'keeps the current login without recursive renewal for 403 CURRENT_PASSWORD_INVALID',
    'clears all tabs on SESSION_INVALID',
    'pauses all tabs on confirmed pre-consumption failure 429 and permits explicit retry',
    'pauses all tabs on confirmed pre-consumption failure 503 and permits explicit retry',
    'locks out ambiguous rotation even across reload (0)',
    'persists pending logout across reloads and resolves it before login or recovery',
  ],
  routing: [
    'shows no login or protected view until restoration resolves',
    'removes legacy values and blocks recovery without locks',
    'removes legacy values and blocks recovery without channel',
  ],
}

function check(condition) {
  if (!condition) throw new Error('Invalid session report')
}

const expected = { expired: 10, refreshes: 1, query_replays: 8, write_replays: 0 }

// The JSON can contain secrets, paths and arbitrary errors. Render only fixed
// labels and numeric values derived from checked assertions.
export function sessionReport(raw, root) {
  const lines = []
  let verified = false
  try {
    const report = JSON.parse(raw)
    const files = new Map()
    let passed = 0, failed = 0, skipped = 0
    check(Array.isArray(report.testResults))
    for (const file of report.testResults) {
      check(typeof file.name === 'string' && !files.has(file.name))
      check(Array.isArray(file.assertionResults) && file.assertionResults.length > 0)
      const assertions = new Map()
      files.set(file.name, assertions)
      for (const test of file.assertionResults) {
        check(typeof test.fullName === 'string' && test.fullName && !assertions.has(test.fullName))
        assertions.set(test.fullName, test)
        if (test.status === 'passed') {
          check(Array.isArray(test.failureMessages) && test.failureMessages.length === 0)
          passed++
        } else if (test.status === 'failed') failed++
        else if (['pending', 'skipped', 'todo'].includes(test.status)) skipped++
        else check(false)
      }
    }
    const count = passed + failed + skipped
    check(count === report.numTotalTests && passed === report.numPassedTests && failed === report.numFailedTests)
    lines.push(`files=${files.size} tests=${count} passed=${passed} failed=${failed} skipped=${skipped}`)
    const observed = files.get(resolve(root, 'concurrency.test.js'))?.get(batch)?.meta?.concurrency
    const keys = Object.keys(expected)
    check(keys.every((key) => Number.isSafeInteger(observed?.[key]) && observed[key] >= 0 && observed[key] <= 1000))
    lines.push(keys.map((key) => `${key}=${observed[key]}`).join(' '))
    check(keys.every((key) => observed[key] === expected[key]))
    check(report.success === true && passed > 0 && failed === 0 && skipped === 0)
    check(report.numPendingTests === 0 && report.numTodoTests === 0)
    check(report.numFailedTestSuites === 0 && report.numPendingTestSuites === 0)
    check(Number.isSafeInteger(report.numTotalTestSuites) && report.numTotalTestSuites >= files.size)
    check(report.numPassedTestSuites === report.numTotalTestSuites)
    check(report.testResults.every((file) => file.status === 'passed' && file.message === ''))
    for (const [name, scenarios] of Object.entries(required)) {
      const cases = files.get(resolve(root, `${name}.test.js`))
      check(scenarios.every((name) => cases?.get(name)?.status === 'passed'))
    }
    verified = true
  } catch {
    // Missing, malformed or inconsistent input fails closed without printing it.
  }
  return { verified, text: [...lines, `verified=${verified}`].join('\n') }
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const result = sessionReport(readFileSync(process.argv[2], 'utf8'), 'web/admin/tests/session')
  if (process.argv[3]) appendFileSync(process.argv[3], result.text + '\n')
  else console.log(result.text)
  if (!result.verified) process.exitCode = 1
}
