/** First letter of a pet's name, shown in the avatar until pet photos exist. */
export function petInitial(name: string): string {
  return name.trim().charAt(0).toUpperCase() || '?';
}
