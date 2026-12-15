import { mount } from 'svelte'
import './app.css'
import './lib/design-tokens.css' // must load after app.css: it owns the :root palette
import App from './App.svelte'

const app = mount(App, {
  target: document.getElementById('app'),
})

export default app
