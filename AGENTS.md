# AGENTS.md

Follow [docs/ONBOARDING.md](docs/ONBOARDING.md) when setting up the development environment or a developer’s encrypted secrets.

## Documentation

Do not write any documentation unless explicitly prompted. Never explain in
prose what the code does. If a human does not understand the code, they will
ask their agent. Never include things like "step X has been done but step Y
not yet". This will go stale immediately. In general, documentation should
explain why one of multiple options has been chosen (CPU vs memory tradeoffs
or security vs convenience). Usage of command line tools like opentofu does
not need to be documented, unless they require unusual or custom parameters.
Routine tasks should be scripts instead of documentation whenever possible.
