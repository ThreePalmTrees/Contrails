import type { CSSProperties } from "react";

// AgentLogoInfo is the logo data every agent entry carries.
export interface AgentLogoInfo {
  logo: string;
  logoClass: string | null;
  label: string;
  logoTag: string | null;
}

interface Props {
  agent: AgentLogoInfo;
  style: CSSProperties;
}

// AgentLogo draws an agent's logo and, when the source has one, its tag. The
// Copilot CLI shares the Copilot logo and is told apart by the "CLI" tag.
export function AgentLogo({ agent, style }: Props) {
  return (
    <span className="agent-logo">
      <img
        src={agent.logo}
        alt={agent.label}
        title={agent.label}
        className={agent.logoClass ?? undefined}
        style={style}
      />
      {agent.logoTag && <span className="agent-logo-tag">{agent.logoTag}</span>}
    </span>
  );
}
