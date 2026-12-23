// Runs before the first paint so a dark page never flashes white.
var t = localStorage.theme
document.documentElement.classList.toggle('dark', t === 'dark' || (!t && matchMedia('(prefers-color-scheme: dark)').matches))
