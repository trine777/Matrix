# Competitor Notes — Agent Governance Platforms

## LangGraph (LangChain)
- Graph-based workflow, no governance layer
- Agent directly accesses all tools and state
- No contract abstraction between orchestrator and agent

## CrewAI
- Role-based agent assignment
- No formal quality gates or seat management
- Workflow is imperative, not declarative

## AutoGen (Microsoft)
- Multi-agent conversation framework
- No room/governance concept
- Agent-to-agent communication is direct, ungoverned

## Key Differentiator for Matrix
- Matrix separates governance (Room) from execution (Agent)
- Agent sees only TaskContract, never Room internals
- Quality gates enforce standards at each node boundary
- Seat mechanism manages agent lifecycle with TTL + heartbeat
