// The theme of this device. public/theme.js applies it before the first paint and keeps it.
export type ThemeChoice = 'system' | 'dark' | 'light' | 'black'
declare global { interface Window { meTheme?: { get(): ThemeChoice; set(v: ThemeChoice): void } } }

class Theme {
  choice = $state<ThemeChoice>(typeof window === 'undefined' ? 'system' : window.meTheme?.get() ?? 'system')
  set(v: ThemeChoice) {
    this.choice = v
    window.meTheme?.set(v)
  }
}
export const theme = new Theme()
