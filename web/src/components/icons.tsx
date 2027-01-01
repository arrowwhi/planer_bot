export const PlayIcon = () => (
  <svg className="icon-play" width="9" height="10" viewBox="0 0 9 10" aria-hidden="true">
    <path d="M.5.6v8.8L8.4 5z" fill="currentColor" />
  </svg>
)

export const PauseIcon = () => (
  <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true">
    <path d="M1 0h3v10H1zM6 0h3v10H6z" fill="currentColor" />
  </svg>
)

export const StopIcon = () => (
  <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true">
    <rect width="10" height="10" rx="1.5" fill="currentColor" />
  </svg>
)

export const CheckIcon = () => (
  <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
    <path d="m2.2 6.4 2.6 2.5 5-5.6" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
  </svg>
)

export const CrossIcon = ({ size = 10 }: { size?: number }) => (
  <svg width={size} height={size} viewBox="0 0 10 10" aria-hidden="true">
    <path d="m.6.6 8.8 8.8M9.4.6.6 9.4" stroke="currentColor" strokeWidth="1.1" strokeLinecap="round" vectorEffect="non-scaling-stroke" />
  </svg>
)

export const Chevron = () => (
  <span className="chevron" aria-hidden="true">
    ›
  </span>
)
