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

## Como usar

Precisa de Go 1.26 ou mais novo.

```sh
go install ./cmd/cockpit        # ou: make build (gera bin/cockpit)
cockpit init                    # cria config.yaml e profile.yaml a partir dos exemplos
```

1. Edite o `profile.yaml`: skills com nível (0 a 3), senioridade aceita, piso salarial, famílias e metas.
2. No `config.yaml`, habilite as fontes que quer (`enabled: true`) e, nos ATSs, liste os slugs das empresas.
3. Rode:

```sh
cockpit collect                 # coleta, normaliza e calcula o score
cockpit feed                    # vagas elegíveis ordenadas por fit
cockpit job <id>                # detalhe, prontidão por trilha e kit de aplicação
cockpit today                   # sessão de prática do dia
cockpit serve                   # interface web em http://127.0.0.1:8080
```

Para avaliar uma vaga solta, sem banco: `cockpit score vaga.json`. Para coletar sozinho no intervalo de cada fonte e mandar o resumo diário (Telegram ou e-mail), deixe `cockpit run` rodando. `cockpit help` lista todos os comandos.

## Status

Fases 0 a 4 do roadmap implementadas: perfil, coleta (Greenhouse, Lever, Ashby, Himalayas, Remotive, RemoteOK, We Work Remotely, HN, YC, GitHub e Gupy), normalização, score de fit, prontidão, trilhas, pipeline e fechamento, com CLI e interface web local. Ainda não feitas: aplicação assistida com Playwright (fase 5) e a camada de IA opcional (fase 6).

O plano completo está em [`docs/startup-jobs-cockpit.md`](docs/startup-jobs-cockpit.md).

## Desenvolvimento

```sh
make ci     # gofmt, go vet, staticcheck, testes com -race e build
```

O mesmo conjunto roda no GitHub Actions a cada push e pull request.
