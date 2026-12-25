/** Mirrors backend model.ActorMayManageUser: Leitung must not manage superadmin accounts. */
export function canManageEmployeeByRole(
  actorRole: string | null | undefined,
  targetRole: string,
): boolean {
  if (!actorRole) return false
  if (targetRole === 'superadmin') return actorRole === 'superadmin'
  return true
}

/** Kontorolle für die Anzeige (statt „leitung“, „user“ …). */
export function roleLabel(role: string | null | undefined): string {
  switch (role) {
    case 'superadmin':
      return 'Administration'
    case 'leitung':
      return 'Leitung'
    case 'gruppe':
      return 'Gruppengerät'
    case 'user':
      return 'Mitarbeiter*in'
    default:
      return role || '—'
  }
}
