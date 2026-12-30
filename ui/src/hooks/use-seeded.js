import { useState } from "react"

// useSeeded holds a form that starts from saved values and keeps up with them. `saved` is a flat object of plain
// values (text, numbers, true/false). When a saved value changes under the form (someone else saved, or the page
// loaded it again), every field the user hasn't touched takes the new value; a field they changed keeps what they
// typed. Without this a form opened long ago puts its old values back on the next Save.
//
// Returns [form, set, dirty]: set(key, value) changes one field, dirty says whether the form differs from what is
// saved.
export function useSeeded(saved) {
  const [state, setState] = useState({ form: saved, seed: saved })
  let { form } = state
  const keys = Object.keys(saved)
  if (keys.some((k) => saved[k] !== state.seed[k])) {
    // Adjusting state while rendering: React runs this component again at once, before anything is shown.
    form = { ...form }
    for (const k of keys) if (saved[k] !== state.seed[k] && form[k] === state.seed[k]) form[k] = saved[k]
    setState({ form, seed: saved })
  }
  const set = (key, value) => setState((s) => ({ ...s, form: { ...s.form, [key]: value } }))
  return [form, set, keys.some((k) => form[k] !== saved[k])]
}
