// settle decides where a sheet let go of at y (0 is out, drop is down) comes to rest: a flick
// (px per ms, down is positive) goes its way, otherwise the nearer end wins. True is out.
export function settle(y: number, drop: number, speed: number): boolean {
  if (speed > 0.35) return false
  if (speed < -0.35) return true
  return y < drop / 2
}
