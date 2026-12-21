import { mount } from 'svelte'
import './app.css'
import App from './App.svelte'

// Browsers also frame what a page focuses by itself, with a mouse in hand. The frame is for the
// keyboard: it shows from the first key on, until the next press of a mouse or finger.
const byKeys = (on: boolean) => () => document.documentElement.classList.toggle('by-pointer', !on)
byKeys(false)()
addEventListener('keydown', byKeys(true), true)
addEventListener('pointerdown', byKeys(false), true)

export default mount(App, { target: document.getElementById('app')! })
