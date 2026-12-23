import { mount } from 'svelte'
import './app.css'
import App from './App.svelte'
import { i18n } from './lib/i18n.svelte'

// Browsers also frame what a page focuses by itself, with a mouse in hand. The frame is for the
// keyboard: it shows from the first key on, until the next press of a mouse or finger.
const byKeys = (on: boolean) => () => document.documentElement.classList.toggle('by-pointer', !on)
byKeys(false)()
addEventListener('keydown', byKeys(true), true)
addEventListener('pointerdown', byKeys(false), true)

// The Chinese texts come first, so nothing shows in English and then changes.
void i18n.load().catch(() => {}).then(() => mount(App, { target: document.getElementById('app')! }))
