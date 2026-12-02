# startups-cockpit

Cockpit pessoal para devs no Brasil em busca de vagas remotas em startups, pagas em dólar ou real. Coleta vagas do YC, Hacker News, boards de VCs e Greenhouse/Lever/Ashby, dá a cada uma um score de fit com regras determinísticas e explicáveis com base no seu perfil e metas, e mede sua prontidão para cada processo. IA opcional.

## Como funciona

1. **Preparar:** perfil estruturado em `profile.yaml` (skills, senioridade, piso salarial, moedas, metas com pesos).
2. **Buscar vagas:** coletores por fonte, normalização por regras, filtro de elegibilidade a partir do Brasil e score de fit com detalhamento.
3. **Entrevistar:** trilhas de preparação com progresso por evidência e prontidão por vaga.
4. **Fechar:** faixas salariais coletadas, pipeline de candidaturas e checklist de contrato.

## Princípios

- **Determinístico primeiro:** tudo funciona só com regras, dicionários e APIs. A IA é opcional e desligada por padrão.
- **Explicável:** todo score mostra o que bateu, o que faltou e quanto cada parte pesou.
- **Fonte oficial antes de scraping:** APIs públicas dos ATSs, respeitando termos de uso e rate limits.
- **Local-first:** seus dados ficam com você.

## Status

Em desenvolvimento.
