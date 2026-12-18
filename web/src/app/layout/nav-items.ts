export interface NavItem {
  /** Router path, relative to the app root. */
  readonly path: string;
  readonly label: string;
  /** Material Symbols ligature name. */
  readonly icon: string;
}

/** Top-level destinations, shown as side navigation on wide screens and bottom tabs on phones. */
export const NAV_ITEMS: readonly NavItem[] = [
  { path: '/pets', label: 'Pets', icon: 'pets' },
  { path: '/reminders', label: 'Reminders', icon: 'notifications' },
  { path: '/account', label: 'Account', icon: 'account_circle' },
];
