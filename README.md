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
2. No `config.yaml`, ajuste as fontes (`enabled: true` ou `false`) e, nos ATSs, os slugs das empresas. O exemplo já vem com uma seleção pronta (veja [Fontes](#fontes)).
3. Rode:

```sh
cockpit collect                 # coleta, normaliza e calcula o score
cockpit feed                    # vagas elegíveis ordenadas por fit
cockpit job <id>                # detalhe, prontidão por trilha e kit de aplicação
cockpit today                   # sessão de prática do dia
cockpit serve                   # interface web em http://127.0.0.1:8080
```

Para avaliar uma vaga solta, sem banco: `cockpit score vaga.json`. Para coletar sozinho no intervalo de cada fonte e mandar o resumo diário (Telegram ou e-mail), deixe `cockpit run` rodando. `cockpit help` lista todos os comandos.

## Fontes

O `config.example.yaml` já vem com uma seleção voltada para quem mora no Brasil. Cada fonte tem `enabled`, `every` (intervalo do `cockpit run`), `slugs` e `params`:

| Fonte | `slugs` | `params` | O que traz |
|---|---|---|---|
| `greenhouse`, `lever`, `ashby` | slug do board da empresa | `base_url`; no Lever, `region: eu` | Vagas direto do ATS. A lista padrão tem empresas brasileiras (QuintoAndar, VTEX, Wellhub, EBANX, Stone, Inter, C6, XP, Jusbrasil, Neon…) e estrangeiras com vagas no Brasil, na LATAM ou nas Américas (Canonical, GitLab, Brex, Clara, Kraken, Supabase, Oyster…). |
| `github` | `dono/repositório` | `token`, `max_pages` | Issues dos repositórios de vagas da comunidade (`backend-br/vagas`, `frontendbr/vagas`, `react-brasil/vagas` e outros). Sem token, a API do GitHub aceita 60 requisições por hora. |
| `jobicy` | — | `geo` (padrão `brazil`, que inclui vagas para LATAM e para qualquer lugar), `industry`, `tag`, `max_pages` | Vagas remotas dos últimos 7 dias pela API pública do Jobicy. O uso pede crédito ao Jobicy e o link para a vaga original, que o cockpit mantém. |
| `himalayas` | — | `country` (padrão `BR`), `max_pages` | Vagas remotas abertas ao país. Termos proíbem repassar as vagas: só uso pessoal. |
| `remotive` | — | `category` (ex.: `software-dev`) | Vagas remotas. Mesma restrição de repasse. |
| `wwr` | — | `category` ou `feed` | RSS do We Work Remotely, por categoria. |
| `remoteok` | — | — | API do RemoteOK. |
| `hn` | — | `story_id` | Thread mensal "Who is Hiring?" do Hacker News. |
| `gupy` | termos de busca | `remote_only`, `max_pages` | Portal da Gupy (busca do portal, `portal.gupy.io`), só vagas remotas por padrão. |
| `yc` | — | `stage`, `industry`, `region` | Descobre empresas do YC (`cockpit discover`) e detecta o ATS delas. |
| `a16z` | — | `market`, `min_jobs`, `detect_limit` | Descobre empresas do portfólio da a16z (jobs.a16z.com) e detecta o ATS delas. |
| `rounds` | — | `funds`, `stages`, `days`, `queries`, `check_limit` | Startups com rodada recente nas notícias (Google Notícias) e os e-mails que o site delas publica. Página **Startups**, com rascunho de e-mail. |

Um slug que deixa de existir vira erro só daquela empresa em `cockpit health`; as outras continuam sendo coletadas.

## Status

Fases 0 a 4 do roadmap implementadas: perfil, coleta (Greenhouse, Lever, Ashby, Himalayas, Remotive, RemoteOK, We Work Remotely, Jobicy, HN, YC, GitHub e Gupy), normalização, score de fit, prontidão, trilhas, pipeline e fechamento, com CLI e interface web local. Ainda não feitas: aplicação assistida com Playwright (fase 5) e a camada de IA opcional (fase 6).

O plano completo está em [`docs/startup-jobs-cockpit.md`](docs/startup-jobs-cockpit.md).

## Desenvolvimento

```sh
make ci     # gofmt, go vet, staticcheck, testes com -race e build
```

O mesmo conjunto roda no GitHub Actions a cada push e pull request.
