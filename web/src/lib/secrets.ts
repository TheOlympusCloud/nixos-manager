// Secrets kept with sops-nix (Settings → Secrets): the rules the server applies,
// and where an option form can use one.
import type { SecretFile } from './api'
import { controlFor } from './options'

/** The secret comin pulls a private repository with, and each machine's report token. */
export const cominSecret = 'comin-token'
export const reportSecret = 'nixos-manager-report'

/**
 * For a fleet module's file, the machines that turned the module on or off since it was encrypted (Re-encrypt
 * follows them), and those that did not evaluate, which keep what they had.
 */
export function moduleSecretsNote(f: SecretFile): string {
  if (!f.module || !f.enabledOn) return ''
  const unknown = f.unknown ?? []
  const add = f.enabledOn.filter((m) => !f.machines.includes(m))
  const drop = f.machines.filter((m) => !f.enabledOn!.includes(m) && !unknown.includes(m))
  const verb = (ms: string[], one: string, many: string) => `${ms.join(', ')} ${ms.length === 1 ? one : many}`
  return [
    add.length ? verb(add, `turns ${f.module} on and cannot open these yet`, `turn ${f.module} on and cannot open these yet`) : '',
    drop.length ? verb(drop, `turns ${f.module} off and can still open these`, `turn ${f.module} off and can still open these`) : '',
    unknown.length ? verb(unknown, 'did not evaluate and keeps what it had', 'did not evaluate and keep what they had') : '',
  ]
    .filter(Boolean)
    .join('; ')
}

/** Why the server would refuse this name, or '' (it becomes /run/secrets/<name>). */
export function secretNameProblem(name: string): string {
  if (!name) return ''
  if (!/^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$/.test(name)) return 'Letters, digits, ".", "_" and "-", starting with a letter or digit (at most 100).'
  if (name === 'sops') return '"sops" is the file’s own metadata.'
  if (name.endsWith('_unencrypted')) return 'sops would keep a value named …_unencrypted in plain text.'
  return ''
}

/** Whether an option takes the path of a file, such as a password or token file: a secret fits there. */
export function takesSecretFile(path: string[], type: string): boolean {
  return /(File|_file)$/.test(path.at(-1) ?? '') && controlFor(type).kind === 'text'
}

/** A user's password hash: sops-nix must decrypt it before users are made (neededForUsers). */
export const forUsers = (path: string[]) => path.length === 4 && path[0] === 'users' && path[1] === 'users' && path[3] === 'hashedPasswordFile'

/** Where sops-nix puts a secret on the machine, by default. */
export const secretPath = (name: string, users: boolean) => `${users ? '/run/secrets-for-users' : '/run/secrets'}/${name}`
