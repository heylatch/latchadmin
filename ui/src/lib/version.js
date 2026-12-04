// newer reports whether version a is higher than b ("1.12.3" > "1.12.2"). Missing parts count as 0, so "1.2" equals
// "1.2.0"; anything after a dash ("-beta") is ignored.
export function newer(a, b) {
  const parts = (v) => String(v ?? "").split("-")[0].split(".").map((x) => Number(x) || 0)
  const pa = parts(a)
  const pb = parts(b)
  for (let i = 0; i < Math.max(pa.length, pb.length); i++) {
    const d = (pa[i] || 0) - (pb[i] || 0)
    if (d) return d > 0
  }
  return false
}
