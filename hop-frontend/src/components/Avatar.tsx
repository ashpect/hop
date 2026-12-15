// Avatar — serif initial on a warm pastel disc. Hue is stable per name so the
// same person looks the same everywhere (matches the canvas palette).
const HUES = ["warm", "green", "rose", "violet", "sand"] as const;

function hueFor(name: string): (typeof HUES)[number] {
  let h = 0;
  for (let i = 0; i < name.length; i++) h = (h * 31 + name.charCodeAt(i)) >>> 0;
  return HUES[h % HUES.length];
}

export function Avatar({
  name,
  size = 40,
  hue,
}: {
  name: string;
  size?: number;
  hue?: (typeof HUES)[number];
}) {
  const initial = (name || "?").trim().charAt(0).toUpperCase();
  return (
    <span
      className={"avatar " + (hue ?? hueFor(name || "?"))}
      style={{ width: size, height: size, fontSize: Math.round(size * 0.45) }}
      aria-hidden="true"
    >
      {initial}
    </span>
  );
}
