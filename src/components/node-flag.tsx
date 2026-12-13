import { useId } from "react"
import { GlobeIcon } from "lucide-react"

export function NodeFlag({ region, className }: { region: string; className?: string }) {
  const clipId = useId()
  const codes: Record<string, string> = {
    中国大陆: "CN",
    中国香港: "HK",
    中国台湾: "TW",
    日本: "JP",
    新加坡: "SG",
    韩国: "KR",
    美国: "US",
    英国: "GB",
    德国: "DE",
    澳大利亚: "AU",
    加拿大: "CA",
    法国: "FR",
    荷兰: "NL",
  }
  const code = codes[region]
  if (!code) return <GlobeIcon className={className} aria-hidden="true" />

  return (
    <svg viewBox="0 0 32 32" className={className} aria-hidden="true">
      <defs>
        <clipPath id={clipId}>
          <circle cx="16" cy="16" r="15" />
        </clipPath>
      </defs>
      <g clipPath={`url(#${clipId})`}>
        {code === "CN" && (
          <>
            <path fill="#de2910" d="M0 0h32v32H0z" />
            <text x="4" y="13" fontSize="11" fill="#ffde00">
              ★
            </text>
            <text x="14" y="8" fontSize="3.5" fill="#ffde00">
              ★
            </text>
            <text x="16" y="12" fontSize="3.5" fill="#ffde00">
              ★
            </text>
            <text x="16" y="16" fontSize="3.5" fill="#ffde00">
              ★
            </text>
            <text x="13" y="19" fontSize="3.5" fill="#ffde00">
              ★
            </text>
          </>
        )}
        {code === "TW" && (
          <>
            <path fill="#fe0000" d="M0 0h32v32H0z" />
            <path fill="#000095" d="M0 0h17v16H0z" />
            <circle cx="9" cy="8" r="4.5" fill="#fff" />
            <circle cx="9" cy="8" r="2.7" fill="#000095" />
            <circle cx="9" cy="8" r="2.2" fill="#fff" />
          </>
        )}
        {code === "KR" && (
          <>
            <path fill="#fff" d="M0 0h32v32H0z" />
            <path fill="#cd2e3a" d="M10 16a6 6 0 0 1 12 0 3 3 0 0 1-6 0 3 3 0 0 0-6 0" />
            <path fill="#0047a0" d="M22 16a6 6 0 0 1-12 0 3 3 0 0 1 6 0 3 3 0 0 0 6 0" />
            <path
              d="m5 9 3-3m-2 5 3-3m14 16 3-3m-2 5 3-3m-22-1 3 3m-2-5 3 3M23 8l3 3m-2-5 3 3"
              stroke="#111"
              strokeWidth="1.3"
            />
          </>
        )}
        {code === "DE" && (
          <>
            <path fill="#111" d="M0 0h32v11H0z" />
            <path fill="#d00" d="M0 11h32v10H0z" />
            <path fill="#ffce00" d="M0 21h32v11H0z" />
          </>
        )}
        {code === "FR" && (
          <>
            <path fill="#002395" d="M0 0h11v32H0z" />
            <path fill="#fff" d="M11 0h10v32H11z" />
            <path fill="#ed2939" d="M21 0h11v32H21z" />
          </>
        )}
        {code === "NL" && (
          <>
            <path fill="#ae1c28" d="M0 0h32v11H0z" />
            <path fill="#fff" d="M0 11h32v10H0z" />
            <path fill="#21468b" d="M0 21h32v11H0z" />
          </>
        )}
        {(code === "GB" || code === "AU") && (
          <>
            <path fill="#012169" d="M0 0h32v32H0z" />
            <path d="M0 0 32 32M32 0 0 32" stroke="#fff" strokeWidth="6" />
            <path d="M0 0 32 32M32 0 0 32" stroke="#c8102e" strokeWidth="2.5" />
            <path d="M16 0v32M0 16h32" stroke="#fff" strokeWidth="9" />
            <path d="M16 0v32M0 16h32" stroke="#c8102e" strokeWidth="5" />
            {code === "AU" && (
              <>
                <path fill="#012169" d="M16 0h16v32H16z" />
                <text x="19" y="10" fill="#fff" fontSize="6">
                  ★
                </text>
                <text x="23" y="22" fill="#fff" fontSize="7">
                  ★
                </text>
                <text x="17" y="29" fill="#fff" fontSize="5">
                  ★
                </text>
              </>
            )}
          </>
        )}
        {code === "CA" && (
          <>
            <path fill="#fff" d="M0 0h32v32H0z" />
            <path fill="#d80621" d="M0 0h8v32H0zm24 0h8v32h-8z" />
            <path
              fill="#d80621"
              d="m16 6 2 5 2-2-.4 4 3 1-2.5 2 1 2-4-1 .5 7h-2l.5-7-4 1 1-2-2.5-2 3-1-.4-4 2 2z"
            />
          </>
        )}
        {code === "JP" && (
          <>
            <path fill="#fff" d="M0 0h32v32H0z" />
            <circle cx="16" cy="16" r="6" fill="#bc002d" />
          </>
        )}
        {code === "HK" && (
          <>
            <path fill="#de2910" d="M0 0h32v32H0z" />
            {[0, 72, 144, 216, 288].map((angle) => (
              <path
                key={angle}
                d="M16 15.8c-1.8-2.2-1.1-5.1 1.4-6.8 2.3-1.6 4.1-.9 4.4-.4-1.7.4-1.8 2.1-2.4 3.7-.6 1.7-1.7 2.9-3.4 3.5Z"
                fill="#fff"
                transform={`rotate(${angle} 16 16)`}
              />
            ))}
            <circle cx="16" cy="16" r="1.1" fill="#de2910" />
          </>
        )}
        {code === "SG" && (
          <>
            <path fill="#fff" d="M0 0h32v32H0z" />
            <path fill="#ef3340" d="M0 0h32v16H0z" />
            <circle cx="11" cy="8" r="4.6" fill="#fff" />
            <circle cx="12.5" cy="7.4" r="3.8" fill="#ef3340" />
            {[
              [15, 5],
              [17.5, 6.7],
              [16.6, 9.7],
              [13.4, 9.7],
              [12.5, 6.7],
            ].map(([x, y]) => (
              <circle key={`${x}-${y}`} cx={x} cy={y} r=".65" fill="#fff" />
            ))}
          </>
        )}
        {code === "US" && (
          <>
            <path fill="#fff" d="M0 0h32v32H0z" />
            {Array.from({ length: 7 }, (_, i) => (
              <rect key={i} x="0" y={((i * 32) / 13) * 2} width="32" height={32 / 13} fill="#b22234" />
            ))}
            <path fill="#3c3b6e" d="M0 0h17v17.25H0z" />
            {Array.from({ length: 5 }, (_, row) =>
              Array.from({ length: 5 }, (_, col) => (
                <circle
                  key={`${row}-${col}`}
                  cx={1.8 + col * 3.2}
                  cy={1.7 + row * 3.3}
                  r=".65"
                  fill="#fff"
                />
              ))
            )}
          </>
        )}
      </g>
      <circle cx="16" cy="16" r="15" fill="none" stroke="currentColor" strokeOpacity=".12" />
    </svg>
  )
}
