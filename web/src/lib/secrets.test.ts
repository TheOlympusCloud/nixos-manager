import { describe, expect, it } from 'vitest'
import type { SecretFile } from './api'
import { forUsers, moduleSecretsNote, secretNameProblem, secretPath, takesSecretFile } from './secrets'

describe('a fleet module’s secrets', () => {
  const file = (machines: string[], enabledOn: string[] | null, unknown: string[] = [], module = 'bsc'): SecretFile => ({
    path: `secrets/modules/${module}.json`,
    host: `module:${module}`,
    module,
    names: ['bsc-password'],
    machines,
    enabledOn,
    unknown: enabledOn && unknown,
    stale: false,
    locked: false,
  })
  it('say which machines turned the module on or off since they were encrypted', () => {
    expect(moduleSecretsNote(file(['ares'], ['ares']))).toBe('')
    expect(moduleSecretsNote(file(['ares'], ['ares', 'athena']))).toBe('athena turns bsc on and cannot open these yet')
    expect(moduleSecretsNote(file(['ares', 'hades'], []))).toBe('ares, hades turn bsc off and can still open these')
    expect(moduleSecretsNote(file(['hades'], ['ares']))).toBe('ares turns bsc on and cannot open these yet; hades turns bsc off and can still open these')
  })
  it('tell a machine that did not evaluate from one that turned the module off', () => {
    expect(moduleSecretsNote(file(['ares', 'hades'], ['ares'], ['hades']))).toBe('hades did not evaluate and keeps what it had')
    expect(moduleSecretsNote(file(['hades'], ['ares'], ['hades', 'zeus']))).toBe(
      'ares turns bsc on and cannot open these yet; hades, zeus did not evaluate and keep what they had',
    )
  })
  it('say nothing while the working copy is evaluated, or for other files', () => {
    expect(moduleSecretsNote(file(['ares'], null))).toBe('')
    expect(moduleSecretsNote({ ...file(['ares'], ['web']), module: undefined })).toBe('')
  })
})

describe('secret names', () => {
  it('takes what the server takes', () => {
    for (const ok of ['', 'wifi', 'comin-token', 'api.key_2', 'A'.repeat(100)]) expect(secretNameProblem(ok)).toBe('')
    for (const bad of ['-x', 'a/b', '../x', 'with space', 'A'.repeat(101), 'sops', 'pass_unencrypted', 'é']) expect(secretNameProblem(bad)).not.toBe('')
  })
})

describe('options that take a secret file', () => {
  it('are file paths given as text', () => {
    expect(takesSecretFile(['services', 'tailscale', 'authKeyFile'], 'null or absolute path')).toBe(true)
    expect(takesSecretFile(['users', 'users', 'pablo', 'hashedPasswordFile'], 'null or string')).toBe(true)
    expect(takesSecretFile(['services', 'x', 'environmentFile'], 'null or path')).toBe(true)
    expect(takesSecretFile(['services', 'x', 'token_file'], 'string')).toBe(true)
    expect(takesSecretFile(['services', 'x', 'environmentFiles'], 'list of absolute path')).toBe(false)
    expect(takesSecretFile(['services', 'x', 'dataDir'], 'path')).toBe(false)
    expect(takesSecretFile(['services', 'x', 'configFile'], 'attribute set of anything')).toBe(false)
  })
  it('puts a password hash where it is there before users are made', () => {
    expect(forUsers(['users', 'users', 'pablo', 'hashedPasswordFile'])).toBe(true)
    expect(forUsers(['users', 'users', 'pablo', 'passwordFile'])).toBe(false)
    expect(forUsers(['services', 'x', 'hashedPasswordFile'])).toBe(false)
    expect(secretPath('pw', true)).toBe('/run/secrets-for-users/pw')
    expect(secretPath('wifi', false)).toBe('/run/secrets/wifi')
  })
})
