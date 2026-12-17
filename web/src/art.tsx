import { useId, useState } from "react";

export function Mark() {
  return (
    <svg
      width="32"
      height="32"
      viewBox="0 0 32 32"
      fill="var(--orange)"
      aria-hidden="true"
    >
      <path d="M1 12 13 2h10L11 12zM1 24 24 5h7v5L8 29H1zM15 29l16-13v8l-6 5z" />
    </svg>
  );
}

const faces = [
  ["#c5d8ff", "#e6a079", "#532e24", "#315ccc"],
  ["#ffccaf", "#f9be8c", "#191e2f", "#e56237"],
  ["#c4e7de", "#986044", "#1f2430", "#0e7770"],
  ["#e9d8fc", "#ffc49b", "#8b442b", "#7952ac"],
  ["#ffde90", "#ecb389", "#28242b", "#405272"],
  ["#caddfb", "#bd704b", "#4a251f", "#5b59ac"],
];
export function Avatar({
  id,
  size = 34,
  src,
}: {
  id: number;
  size?: number;
  src?: string | null;
}) {
  const [failed, setFailed] = useState<string>();
  if (src && src !== failed)
    return (
      <img
        alt=""
        width={size}
        height={size}
        className="shrink-0 rounded-full object-cover"
        src={src}
        onError={() => setFailed(src)}
      />
    );
  const n = (id + 5) % 6,
    [bg, skin, hair, shirt] = faces[n];
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 48 48"
      className="shrink-0 rounded-full"
      aria-hidden="true"
    >
      <rect width="48" height="48" fill={bg} />
      {n % 2 === 1 && <path d="M8 37V22Q6 4 24 4t16 19l2 14z" fill={hair} />}
      <path d="M5 51Q6 35 24 35t19 16" fill={shirt} />
      <path d="M19 30v7q5 6 10 0v-7" fill={skin} />
      <path fill={skin} d="M12 19Q11 8 24 8t12 11v9q-12 17-24 0z" />
      <path
        fill={hair}
        d={
          n % 2
            ? "M10 28C6 13 12 5 24 5s16 9 13 21l-4-7-6-6q-3 6-14 8l-1 6z"
            : "M11 25Q3 10 15 9 17 2 28 5q14 1 9 19l-5-8q-8 3-17 1z"
        }
      />
      <g fill="#292022">
        <circle cx="19" cy="24" r="1.25" />
        <circle cx="29" cy="24" r="1.25" />
      </g>
      <path
        d="M22 30q2 2 5 0"
        fill="none"
        stroke="#743e39"
        strokeLinecap="round"
        strokeWidth="1.3"
      />
      {n % 3 === 2 && (
        <path
          stroke="#292335"
          strokeWidth="1.4"
          fill="none"
          d="M14 21h9v5q-5 4-9 0zm12 0h9v5q-5 4-9 0zm-3 2h3"
        />
      )}
    </svg>
  );
}

const palettes = [
  ["#dae8ff", "#4e86ff", "#2453db", "#15359d", "#92c1ff"],
  ["#ffdfc8", "#ff8651", "#ef5628", "#9e361d", "#ffb177"],
  ["#e7dfff", "#a385ff", "#7954df", "#482c9d", "#cbbaff"],
  ["#c7eee4", "#36c19c", "#138d78", "#075247", "#89dfc4"],
  ["#fbeab3", "#ffc741", "#e29024", "#824322", "#ffda7c"],
];
function kind(tag: string) {
  const known: Record<string, number> = {
    kubernetes: 0,
    postgresql: 1,
    react: 2,
    go: 3,
    platform: 4,
  };
  return known[tag] ?? (tag?.codePointAt(0) || 0) % 5;
}
export function tagColor(tag: string) {
  const [, , , dark, light] = palettes[kind(tag)];
  return `light-dark(${dark}, ${light})`;
}

export function Cover({ tag }: { tag: string }) {
  const k = kind(tag),
    [bg, main, deep, ink, light] = palettes[k],
    uid = useId();
  const stroke = {
    stroke: ink,
    strokeWidth: 1.4,
    strokeLinejoin: "round" as const,
  };
  return (
    <svg viewBox="0 0 192 144" className="cover" aria-hidden="true">
      <defs>
        <pattern id={uid} width="12" height="12" patternUnits="userSpaceOnUse">
          <circle cx="6" cy="6" r=".8" fill={ink} opacity=".32" />
        </pattern>
        <linearGradient id={uid + "g"} x2="1" y2="1">
          <stop stopColor="white" />
          <stop offset="1" stopColor={light} />
        </linearGradient>
      </defs>
      <rect width="192" height="144" fill={bg} />
      <rect width="192" height="144" fill={`url(#${uid})`} />
      <g {...stroke} fill="none" opacity=".62" strokeWidth=".85">
        <path
          d="M-5 106 192 -2M0 15l198 109M-5 49l185 103M1 142 201 32"
          strokeDasharray="3 4"
        />
        <path d="M19 23h10m-5-5v10m139 92h10m-5-5v10" />
      </g>
      {k === 0 || k === 4 ? (
        <g {...stroke} transform="translate(96 72)">
          {[28, 0, -28].map((dy, i) => (
            <g key={dy} transform={`translate(0 ${dy})`}>
              <path fill={deep} d="M-53 0 0 27 53 0v8L0 35-53 8z" />
              <path fill={main} d="M-53 0 0 27v8L-53 8z" />
              <path
                fill={i === 2 ? `url(#${uid}g)` : light}
                d="M-53 0 0-27 53 0 0 27z"
              />
              <path
                d="M-35-9 18 18M-17-18 36 9M-35 9 18-18M-17 18 36-9"
                opacity=".7"
                strokeWidth=".85"
              />
            </g>
          ))}
          <path d="M0-27 18-36 0-45-18-36Z" fill={main} />
          <path d="M0-27v10l18-9v-10Z" fill={deep} />
          <path d="M0-27v10l-18-9v-10Z" fill={light} />
        </g>
      ) : k === 1 ? (
        <g {...stroke}>
          {[87, 61, 35].map((y) => (
            <g key={y} transform={`translate(96 ${y})`}>
              <path
                fill={main}
                d="M-40 0a40 16 0 0 1 80 0v20a40 16 0 0 1-80 0z"
              />
              <path
                fill={deep}
                d="M0 16a40 16 0 0 0 40-16v20a40 16 0 0 1-40 16Z"
              />
              <ellipse rx="40" ry="16" fill={`url(#${uid}g)`} />
              <ellipse rx="29" ry="10" fill={light} strokeWidth="1" />
              <circle r="2.2" fill="white" cx="-29" cy="20" />
              <circle r="2.2" fill="white" cx="-20" cy="23" />
            </g>
          ))}
          <path fill="none" d="M53 59C-13 111 71 117 151 68q26-17-9-24" />
          <circle r="5" cx="148" cy="70" fill="white" />
        </g>
      ) : k === 2 ? (
        <g {...stroke} transform="translate(96 72)">
          <circle r="34" fill={`url(#${uid}g)`} />
          {Array.from({ length: 7 }, (_, i) => (
            <ellipse
              key={i}
              rx="34"
              ry="13"
              transform={`rotate(${26 * i})`}
              fill="none"
              stroke={deep}
              strokeWidth="1"
            />
          ))}
          {[0, 60, 120].map((a) => (
            <g transform={`rotate(${a})`} key={a}>
              <ellipse rx="61" ry="21" fill="none" />
              <circle cx="-60" cy="4" r="6" fill={main} />
              <circle cx="60" cy="-4" r="4" fill="white" />
            </g>
          ))}
          <circle r="8" fill={deep} />
        </g>
      ) : (
        <g {...stroke}>
          {[0, 1, 2, 3].map((i) => (
            <g key={i} transform={`translate(${42 + 36 * i} ${83 - i * 13})`}>
              <path
                d={`M-16 0 0 9 16 0v${24 + i * 6}l-16 9-16-9Z`}
                fill={main}
              />
              <path d={`M0 9 16 0v${24 + i * 6}l-16 9Z`} fill={deep} />
              <path d="M-16 0 0-9 16 0 0 9Z" fill={light} />
              <circle r="4" cy="-15" fill="white" />
            </g>
          ))}
          <path d="M42 68 78 55 114 42 150 29" fill="none" />
        </g>
      )}
    </svg>
  );
}
