import { setNonce } from 'get-nonce'

// The server puts a fresh value here on every page load; see the CSP in api.go.
export const cspNonce = document.querySelector<HTMLMetaElement>('meta[name=csp-nonce]')?.content
if (cspNonce) setNonce(cspNonce)
