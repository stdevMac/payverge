/**
 * Uppercase first character of a name, "" when it is empty. Reads a whole code
 * point: `name[0]` is half a character when the name starts with an emoji.
 */
export function nameInitial(name: string | null | undefined): string {
  return (Array.from(name?.trim() ?? "")[0] ?? "").toUpperCase();
}
