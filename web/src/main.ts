import { mount } from 'svelte';
import './app.css';
import App from './App.svelte';
import { registerServiceWorker } from './lib/webpush';

const target = document.getElementById('app');
if (!target) {
	throw new Error('index.html has no #app element');
}

registerServiceWorker();

export default mount(App, { target });
