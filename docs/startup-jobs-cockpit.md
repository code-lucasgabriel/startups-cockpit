# Startup Jobs Cockpit

> Um cockpit para quem mora no Brasil e quer trabalhar remoto em startups, ganhando em dólar ou em real. Crawlers coletam vagas de startups, um score determinístico mede o fit com o seu perfil e as suas metas de carreira, e trilhas de preparação mostram quão pronto você está para o processo de cada empresa.

**Status:** documento de referência (produto + técnico) · **Versão:** 0.1 · **Data:** dez/2026

---

## Sumário

1. [Visão geral](#1-visão-geral)
2. [Princípios de produto](#2-princípios-de-produto)
3. [Para quem é e como se usa](#3-para-quem-é-e-como-se-usa)
4. [Capabilities](#4-capabilities)
5. [Fluxogramas](#5-fluxogramas)
6. [Fontes de vagas](#6-fontes-de-vagas)
7. [Modelo de dados](#7-modelo-de-dados)
8. [Score de fit](#8-score-de-fit)
9. [Prontidão por vaga](#9-prontidão-por-vaga)
10. [Trilhas de preparação](#10-trilhas-de-preparação)
11. [Regras de normalização e elegibilidade](#11-regras-de-normalização-e-elegibilidade)
12. [Camada de IA opcional](#12-camada-de-ia-opcional)
13. [Arquitetura técnica](#13-arquitetura-técnica)
14. [Roadmap](#14-roadmap)
15. [Riscos, limites e compliance](#15-riscos-limites-e-compliance)
16. [Métricas de sucesso](#16-métricas-de-sucesso)
17. [Glossário](#17-glossário)

---

## 1. Visão geral

### O problema

Quem está no Brasil e quer uma vaga remota em startup, paga em dólar ou em real, enfrenta quatro problemas:

1. **As vagas estão espalhadas.** Startups publicam primeiro no próprio ATS (Greenhouse, Lever, Ashby), em boards de VCs, no Y Combinator e no Hacker News. LinkedIn e agregadores chegam depois, ou nunca.
2. **"Remote" não quer dizer "remoto do Brasil".** Boa parte das vagas remotas é `Remote (US)` ou exige autorização de trabalho nos EUA. Filtrar isso na mão consome tempo.
3. **Não há como saber o fit de forma objetiva.** A pessoa aplica para tudo ("duzentas candidaturas, três respostas automáticas") ou para quase nada.
4. **A preparação fica desconectada das vagas.** O estudo de LeetCode, system design e inglês acontece sem saber o que cada processo vai cobrar.

### A solução

Um cockpit pessoal com quatro etapas, a mesma estrutura usada por programas de recolocação internacional como o Dev na Gringa (Coders):

| Etapa | O que o cockpit faz |
|---|---|
| **1. Preparar** | Perfil estruturado, CV e LinkedIn, banco de histórias STAR, inglês diário |
| **2. Buscar vagas** | Crawlers + normalização + filtro de elegibilidade + score de fit explicável |
| **3. Entrevistar** | Trilhas com barra de progresso (live coding, system design, code review, screenings) e prontidão por vaga |
| **4. Fechar** | Faixas salariais coletadas para negociar, checklist de contrato e PJ |

### O diferencial

- **Fit + prontidão por vaga.** Cada vaga tem dois números: quanto ela combina com você e quão pronto você está para o processo dela. Por exemplo: "fit 85, prontidão 40, falta system design".
- **Determinístico e explicável.** O score funciona só com regras e APIs, e mostra de onde veio cada ponto. IA é uma camada opcional.

### Não-objetivos

- Não é uma plataforma de mentoria: não substitui mocks com pessoas, mentores nem análise humana de entrevistas.
- Não é um job board público: as vagas coletadas são para uso pessoal, não para republicar.
- Não dá conselho jurídico ou fiscal: indica profissionais.

---

## 2. Princípios de produto

| # | Princípio | Na prática |
|---|---|---|
| P1 | **Determinístico primeiro** | Tudo funciona com regras, dicionários e APIs. IA só adiciona campos e sugestões, nunca é a fonte da verdade. |
| P2 | **Explicável** | Todo score vem com o detalhamento: quais skills bateram, quais faltaram, quais filtros passaram. |
| P3 | **Progresso por resultado, não por checkbox** | A barra sobe com problema resolvido no tempo, nota de mock e resposta gravada. "Vi o vídeo" não conta. |
| P4 | **Honesto sobre limites** | O app indica mocks com gente (interviewing.io, mentores) em vez de fingir que os substitui. |
| P5 | **Fonte oficial antes de scraping** | Prefere APIs públicas dos ATSs e feeds oficiais. Respeita robots.txt, termos de uso e rate limits. |
| P6 | **Referência, não cópia** | Usa as etapas de programas como a Coders como estrutura, sem o material, o nome ou a identidade visual deles. |
| P7 | **Local-first** | Seus dados (perfil, CV, progresso) ficam com você. Roda localmente ou num servidor seu. |

---

## 3. Para quem é e como se usa

### Persona principal

Dev no Brasil, de estágio a sênior, que quer:
- vagas **100% remotas** em startups (internacionais ou brasileiras);
- pagamento em **USD** (contractor, PJ ou via EOR como Deel/Oyster/Remote.com) ou em **BRL** (CLT/PJ);
- áreas específicas (ex.: Platform, Infra, DevTools, Data, Web3 infra);
- preparação contínua sem depender de um curso pago.

### Jornada de uso

**Setup (uma vez, ~30 min)**
1. Preenche o perfil: skills com nível e anos, cargos-alvo, senioridade, piso salarial, moedas aceitas, fuso e metas de carreira com pesos.
2. Sobe o CV (PDF) e o link do LinkedIn, só como referência. O perfil estruturado é a fonte do score.
3. Escolhe fontes e frequência de coleta.
4. Marca o ponto de partida das trilhas (ex.: problemas da NeetCode 150 já resolvidos).

**Uso diário (~5 min)**
1. Abre o feed "Novas vagas elegíveis", ordenado por fit.
2. Para cada vaga, vê o detalhamento do score e a prontidão. Salva, descarta ou aplica.
3. Faz a sessão do dia: um problema, revisão espaçada, 15 min de inglês gravado.

**Uso semanal**
1. Revisa o pipeline (salva → aplicada → em processo → oferta).
2. Vê as lacunas mais citadas nas vagas salvas (ex.: "Kubernetes aparece em 70% e você está em nível 1").
3. Ajusta pesos de metas se mudou de foco.

**Na reta final**
1. Prontidão específica para a empresa (trilhas com mais peso no processo dela).
2. Faixa salarial de referência para cargo e senioridade.
3. Checklist de contrato antes de assinar.

---

## 4. Capabilities

### 4.1 Coleta (crawlers)

- Coletores por fonte com interface comum: `fetch() → []RawJob`.
- Agendamento por fonte (ex.: ATSs a cada 6h, HN uma vez por mês, YC diário).
- **Descoberta de empresas:** diretório do YC (`isHiring`), boards de VCs e lista manual alimentam um registro `company → ATS + slug`.
- **Detecção de ATS:** dado o domínio da empresa, testa os padrões conhecidos (`boards.greenhouse.io/{slug}`, `jobs.lever.co/{slug}`, `jobs.ashbyhq.com/{slug}`) e grava o que respondeu.
- Deduplicação por `(company, title normalizado, location)` e por URL canônica.
- Histórico: data em que a vaga apareceu e em que sumiu (útil para saber há quanto tempo está aberta).
- Respeita rate limit por fonte e envia `User-Agent` identificável.

### 4.2 Normalização

Transforma `RawJob` em `Job` com campos padronizados, só com regras (ver [seção 11](#11-regras-de-normalização-e-elegibilidade)):
- elegibilidade geográfica (`brazil_eligible`: yes / no / unknown);
- senioridade a partir do título;
- tipo de contrato e moeda;
- faixa salarial (quando houver) convertida para USD/ano;
- skills extraídas por dicionário de sinônimos;
- família do cargo (platform, backend, frontend, data, mobile, web3…);
- seções da descrição (requirements e nice-to-have), quando detectáveis.

### 4.3 Perfil

- Arquivo `profile.yaml` (ou formulário que gera o YAML).
- Skills com nível (0–3) e anos.
- Cargos-alvo, senioridade aceita (faixa), piso salarial por moeda.
- Restrições: fuso máximo de diferença, aceita contractor/PJ/CLT.
- Metas de carreira com pesos (ex.: `platform: 1.0`, `web3-infra: 0.6`, `early-stage: 0.8`).
- Lista de empresas bloqueadas e favoritas.

### 4.4 Score de fit

- Filtros duros eliminam o que não serve (local, piso, senioridade, contrato).
- Score 0–100 ponderado e explicável (ver [seção 8](#8-score-de-fit)).
- Detalhamento visível: o que bateu, o que faltou, quanto cada parte pesou.

### 4.5 Prontidão por vaga

- Cada família de cargo tem um "loop de entrevista" esperado, com pesos por trilha.
- Prontidão = progresso das trilhas ponderado por esses pesos (ver [seção 9](#9-prontidão-por-vaga)).
- Mostra a maior lacuna: "Para esta vaga, sua maior lacuna é system design (30%)".

### 4.6 Trilhas de preparação

- Trilhas com barra de progresso baseada em evidência (ver [seção 10](#10-trilhas-de-preparação)).
- Links para plataformas externas (NeetCode, LeetCode, Hello Interview, ByteByteGo, interviewing.io).
- Revisão espaçada com intervalos fixos (1, 3, 7, 14, 30 dias).
- Sequência diária (streak) para inglês e prática.

### 4.7 Pipeline

- Estados: `new → saved → applied → screening → interviewing → offer → accepted | rejected | withdrawn`.
- Datas de cada transição, notas e lembretes de follow-up (ex.: 7 dias sem resposta).
- Registro do que foi cobrado em cada entrevista, que alimenta os pesos da trilha da empresa.

### 4.8 Aplicação

Níveis, do mais robusto ao mais frágil:
1. **Abrir a vaga com dados prontos:** link direto + texto copiável (resumo, links, respostas padrão).
2. **Cover letter por template:** variáveis `{company}`, `{role}`, `{top_skills}`, `{why_company}`.
3. **Autofill por ATS (fase posterior):** Playwright preenche os campos padrão de formulários Greenhouse/Lever/Ashby (nome, e-mail, LinkedIn, CV). Perguntas abertas ficam para você. Nunca envia sem confirmação.

### 4.9 Fechamento

- Faixas salariais coletadas (p25 / p50 / p75) por família, senioridade e região de elegibilidade.
- Calculadora: USD/mês ↔ BRL/mês, contractor vs. CLT (só conversão, não tributação).
- Checklist de contrato: moeda, forma de pagamento, rescisão, PI, exclusividade, férias, equipamento.
- Jurídico e fiscal: indica profissional, não aconselha.

### 4.10 Camada de IA (opcional)

Ver [seção 12](#12-camada-de-ia-opcional). Desligada por padrão.

---

## 5. Fluxogramas

### 5.1 Visão geral

```mermaid
flowchart LR
    subgraph P1["1 · Preparar"]
        PR["Perfil estruturado<br/>profile.yaml"]
        CV["CV / LinkedIn"]
        ST["Banco STAR"]
    end
    subgraph P2["2 · Buscar vagas"]
        CR["Crawlers"] --> NO["Normalização<br/>por regras"]
        NO --> EL{"Elegível<br/>do Brasil?"}
        EL -- não --> DS["Descartada"]
        EL -- sim --> SC["Score de fit"]
    end
    subgraph P3["3 · Entrevistar"]
        TR["Trilhas de preparação"] --> RD["Prontidão por vaga"]
    end
    subgraph P4["4 · Fechar"]
        NG["Negociação<br/>faixas coletadas"]
        CT["Checklist de contrato"]
    end
    PR --> SC
    SC --> FD["Feed priorizado"]
    RD --> FD
    FD --> PL["Pipeline"]
    PL --> NG
    NG --> CT
```

### 5.2 Pipeline de coleta

```mermaid
flowchart TD
    A["Agendador"] --> B["Descoberta de empresas<br/>YC · boards de VC · lista manual"]
    B --> C["Detecção de ATS<br/>Greenhouse · Lever · Ashby"]
    C --> D["Registro company → ATS + slug"]
    A --> E["Coletores de ATS"]
    A --> F["Coletores de boards<br/>Himalayas · RemoteOK · WWR · Remotive"]
    A --> G["HN Who is Hiring<br/>mensal"]
    A --> H["Fontes BR<br/>Gupy · repositórios GitHub"]
    D --> E
    E --> I["RawJob"]
    F --> I
    G --> I
    H --> I
    I --> J["Dedup"]
    J --> K["Normalização"]
    K --> L[("Banco de vagas")]
    L --> M["Score + prontidão"]
    M --> N["Notificação de vagas novas"]
```

### 5.3 Cálculo do score

```mermaid
flowchart TD
    J["Job normalizado"] --> F1{"Elegível<br/>do Brasil?"}
    F1 -- não --> X["Descartada<br/>motivo registrado"]
    F1 -->|"sim ou unknown"| F2{"Salário ≥ piso<br/>ou não informado?"}
    F2 -- não --> X
    F2 -- sim --> F3{"Senioridade<br/>na faixa?"}
    F3 -- não --> X
    F3 -- sim --> F4{"Contrato<br/>aceito?"}
    F4 -- não --> X
    F4 -- sim --> S["Subscores 0–1"]
    S --> S1["Skills 40%"]
    S --> S2["Família do cargo 20%"]
    S --> S3["Metas 20%"]
    S --> S4["Senioridade 10%"]
    S --> S5["Remuneração 10%"]
    S1 --> T["Fit 0–100<br/>+ detalhamento"]
    S2 --> T
    S3 --> T
    S4 --> T
    S5 --> T
```

### 5.4 Ciclo de preparação

```mermaid
flowchart LR
    A["Vagas salvas"] --> B["Lacunas agregadas<br/>skills e trilhas"]
    B --> C["Plano da semana"]
    C --> D["Prática<br/>problema · design · fala gravada"]
    D --> E["Evidência registrada<br/>tempo · nota · gravação"]
    E --> F["Revisão espaçada<br/>1 · 3 · 7 · 14 · 30 dias"]
    F --> G["Barra de progresso"]
    G --> H["Prontidão por vaga"]
    H --> A
```

### 5.5 Estados de uma vaga no pipeline

```mermaid
stateDiagram-v2
    [*] --> new
    new --> saved
    new --> dismissed
    saved --> applied
    saved --> dismissed
    applied --> screening
    applied --> rejected
    screening --> interviewing
    screening --> rejected
    interviewing --> offer
    interviewing --> rejected
    offer --> accepted
    offer --> declined
    applied --> withdrawn
    interviewing --> withdrawn
    accepted --> [*]
    rejected --> [*]
    declined --> [*]
    withdrawn --> [*]
    dismissed --> [*]
```

---

## 6. Fontes de vagas

### 6.1 Prioridade 1: APIs públicas e feeds oficiais

| Fonte | Endpoint | Frequência | Observações |
|---|---|---|---|
| **Greenhouse** | `https://boards-api.greenhouse.io/v1/boards/{token}/jobs?content=true` | 6h | Sem autenticação para GET. Muito usado por startups e scale-ups. |
| **Lever** | `https://api.lever.co/v0/postings/{company}?mode=json` (UE: `api.eu.lever.co`) | 6h | Respeitar 1 requisição/segundo. |
| **Ashby** | `https://api.ashbyhq.com/posting-api/job-board/{name}?includeCompensation=true` | 6h | Muito comum em startups recentes do YC. Traz remuneração estruturada. |
| **Workable / SmartRecruiters / Recruitee** | APIs públicas de board | 12h | Fase 2. |
| **YC (diretório)** | `https://yc-oss.github.io/api/companies/all.json` | diário | Projeto comunitário, atualizado diariamente. Campo `isHiring`. Usar para descobrir empresas e depois ir ao ATS. |
| **YC Work at a Startup** | páginas públicas | diário | Atenção: muito "remote" é `Remote (US)`. |
| **HN "Who is Hiring?"** | `https://hn.algolia.com/api/v1/search_by_date?tags=story,author_whoishiring` + `/api/v1/items/{id}` | mensal | Sem chave. Thread no 1º dia útil do mês. Cabeçalho costuma seguir `Empresa \| Cargo \| Local \| ...`. |
| **Himalayas** | `https://himalayas.app/jobs/api/search?country=BR` | diário | Filtros por país, fuso e senioridade. **Termos proíbem repassar vagas para terceiros:** uso pessoal ok. |
| **Remotive** | `https://remotive.com/api/remote-jobs` | diário | Mesma restrição de redistribuição. |
| **RemoteOK** | `https://remoteok.com/api` | diário | Exige atribuição/link de volta. |
| **We Work Remotely** | `https://weworkremotely.com/remote-jobs.rss` (+ RSS por categoria) | diário | Uso livre com atribuição. |
| **Jobicy** | `https://jobicy.com/api/jobs?geo=brazil&industry=engineering` | diário | API pública sem chave, vagas dos últimos 7 dias, filtro por país (inclui LATAM e "anywhere"). Pede crédito e link para a vaga original. |

### 6.2 Prioridade 2: descoberta via VCs

| Fonte | Como usar |
|---|---|
| Boards de portfólio (a16z, Sequoia, Techstars, Kaszek, Canary, monashees…) | Muitos rodam em Getro/Consider. Extrair **empresas** e domínios, depois coletar direto do ATS. |
| Agregadores de boards de VC (ex.: RolesHQ) | Lista inicial de empresas. |

### 6.3 Prioridade 3: Brasil e LATAM

| Fonte | Como coletar | Observações |
|---|---|---|
| **Gupy** (`portal.gupy.io`) | JSON que a própria página de busca carrega | robots.txt permite o portal. Principal ATS de empresas brasileiras. |
| **GitHub** (`backend-br/vagas`, `frontendbr/vagas` e forks) | GitHub REST API: `GET /repos/{owner}/{repo}/issues?state=open` | Cada vaga é uma issue, com labels como `Remoto`, `PJ`, `CLT`. |
| **Remotar** | HTML | Board brasileiro de vagas 100% remotas. Verificar termos. |
| **web3.career / cryptojobslist** | HTML | Vagas web3 com filtros LATAM/Brasil. Verificar termos. |
| **Jobgether (LATAM), Torre** | HTML | Agregadores com foco LATAM. |

### 6.4 Fora do escopo

| Fonte | Motivo |
|---|---|
| **LinkedIn** | Termos proíbem scraping, há bloqueio ativo e histórico de litígio (hiQ v. LinkedIn). Usar alertas por e-mail manualmente. |
| **Wellfound** | Anti-bot forte e termos restritivos. Uso manual. |
| **Marketplaces de talento** (Strider, Revelo, Turing, Arc) | Não há vagas para coletar: você cria perfil e eles fazem o match. |

---

## 7. Modelo de dados

### 7.1 Entidades

```mermaid
erDiagram
    COMPANY ||--o{ JOB : publica
    COMPANY {
        string id
        string name
        string domain
        string ats
        string ats_slug
        string_list tags
        string source
    }
    JOB ||--o| APPLICATION : gera
    JOB {
        string id
        string company_id
        string title
        string url
        string family
        string seniority
        string brazil_eligible
        string contract_type
        string currency
        int salary_min_usd_year
        int salary_max_usd_year
        string_list skills_required
        string_list skills_nice
        datetime first_seen
        datetime last_seen
    }
    JOB ||--|| SCORE : recebe
    SCORE {
        string job_id
        int fit
        int readiness
        json breakdown
        string_list hard_filter_fails
    }
    APPLICATION {
        string job_id
        string state
        json history
        string notes
    }
    TRACK ||--o{ EVIDENCE : acumula
    TRACK {
        string id
        string name
        float progress
    }
    EVIDENCE {
        string track_id
        string item_id
        datetime at
        int minutes
        int self_score
        datetime next_review
    }
```

### 7.2 Exemplo de `profile.yaml`

```yaml
name: "Seu Nome"
location:
  country: BR
  timezone: America/Sao_Paulo
  max_tz_diff_hours: 5

seniority:
  current: junior          # intern | junior | mid | senior | staff
  accept: [junior, mid]

compensation:
  currencies: [USD, BRL]
  floor:
    USD_month: 3000
    BRL_month: 9000
  contracts: [contractor, pj, clt, eor]

target_families:
  platform: 1.0
  infra: 1.0
  devtools: 0.8
  backend: 0.6
  data: 0.5

goals:                      # pesos de 0 a 1
  international_company: 1.0
  usd_pay: 0.9
  early_stage: 0.7
  web3_infra: 0.6
  open_source: 0.4

skills:                     # nível 0-3 · anos
  go:          {level: 3, years: 2}
  kubernetes:  {level: 2, years: 1}
  postgresql:  {level: 2, years: 1}
  kafka:       {level: 1, years: 1}
  terraform:   {level: 1, years: 0.5}
  python:      {level: 2, years: 3}

companies:
  favorite: [supabase]
  blocked: []
```

### 7.3 Exemplo de `Job` normalizado

```json
{
  "id": "ashby:acme:3f2c",
  "company_id": "acme",
  "title": "Platform Engineer",
  "url": "https://jobs.ashbyhq.com/acme/3f2c",
  "family": "platform",
  "seniority": "mid",
  "brazil_eligible": "yes",
  "eligibility_evidence": "Location: Remote (Americas)",
  "contract_type": "contractor",
  "currency": "USD",
  "salary_min_usd_year": 70000,
  "salary_max_usd_year": 100000,
  "skills_required": ["go", "kubernetes", "postgresql", "terraform"],
  "skills_nice": ["kafka", "rust"],
  "first_seen": "2026-12-01T09:00:00-03:00",
  "last_seen": "2026-12-02T09:00:00-03:00",
  "source": "ashby"
}
```

---

## 8. Score de fit

### 8.1 Filtros duros

A vaga sai do feed (com motivo registrado) se falhar em qualquer um:

| Filtro | Regra |
|---|---|
| Elegibilidade | `brazil_eligible == "no"` |
| Salário | faixa informada e `salary_max < piso` |
| Senioridade | `seniority` fora de `accept` (vagas sem senioridade passam) |
| Contrato | tipo detectado e fora de `contracts` |
| Fuso | exige sobreposição incompatível com `max_tz_diff_hours` |
| Empresa | está em `blocked` |

`brazil_eligible == "unknown"` passa, mas com selo **"verificar local"**.

### 8.2 Subscores (0 a 1)

**Skills (peso 0.40)**

```
skills = 0.8 · Σ(nível_req / 3) / |required|  +  0.2 · Σ(nível_nice / 3) / |nice|
```

- `nível_req` = seu nível (0–3) em cada skill exigida, via dicionário de sinônimos.
- Sem seções detectadas: todas as skills da vaga contam como `required`.
- O detalhamento lista skills batidas e faltantes.

**Família do cargo (peso 0.20):** `target_families[job.family]`, 0 se ausente.

**Metas (peso 0.20):** média ponderada das metas que a vaga atende.
- `international_company`: empresa com sede fora do Brasil.
- `usd_pay`: moeda USD ou contrato contractor/EOR.
- `early_stage`: tag de estágio (seed/série A) ou time pequeno.
- `web3_infra`, `open_source`: tags da empresa/vaga.

```
metas = Σ(peso_meta · atende) / Σ(peso_meta)
```

**Senioridade (peso 0.10):** 1.0 se igual à atual; 0.7 se um nível acima; 0.5 se um nível abaixo; 0.5 se não informada.

**Remuneração (peso 0.10):** 0.5 se não informada; senão `clamp((salary_max − piso) / piso, 0, 1)` com piso em USD/ano.

### 8.3 Fórmula final

```
fit = round(100 · (0.40·skills + 0.20·família + 0.20·metas + 0.10·senioridade + 0.10·remuneração))
```

Pesos configuráveis no `config.yaml`.

### 8.4 Exemplo

Vaga "Platform Engineer" do exemplo 7.3, com o perfil 7.2:

| Componente | Cálculo | Valor | Ponderado |
|---|---|---|---|
| Skills | required: go 3, k8s 2, pg 2, tf 1 → (1+0.67+0.67+0.33)/4 = 0.67 · nice: kafka 1, rust 0 → 0.17 | 0.8·0.67 + 0.2·0.17 = 0.57 | 0.227 |
| Família | platform = 1.0 | 1.00 | 0.200 |
| Metas | internacional ✓, USD ✓, early ✓, web3 ✗, OSS ✗ → (1+0.9+0.7)/3.6 | 0.72 | 0.144 |
| Senioridade | mid = um acima de junior | 0.70 | 0.070 |
| Remuneração | max 100k vs piso 36k → clamp(1.78) | 1.00 | 0.100 |
| **Fit** | | | **74** |

Detalhamento exibido: *"Batem: go (3), kubernetes (2), postgresql (2). Fracas: terraform (1). Faltam: rust. Meta não atendida: web3 infra."*

### 8.5 Decisão por vaga

A decisão depende só dos filtros duros e do fit. Aplicar é um jogo de volume e de tempo: a prontidão importa para a entrevista, não para decidir se a candidatura vale a pena. Ela aparece ao lado da decisão como conselho ("estude X antes da entrevista"), nunca a rebaixa.

| Situação | Decisão |
|---|---|
| Falhou em filtro duro, ou fit < 30 | Ignorar |
| Passou, local não confirmado, fit ≥ 30 | **Verificar local e aplicar** |
| Passou, fit ≥ 45 | **Aplicar agora** |
| Passou, 30 ≤ fit < 45 | Aplicar se tiver tempo |

Os limites (`decision.apply_now_fit` e `decision.apply_fit` no `config.yaml`) partem de dois pontos da fórmula 8.3: cada componente vale 0,5 quando não há o que julgar, então 30 é uma vaga sem nenhuma skill em comum e o resto neutro, e 45 é uma vaga com skills um pouco acima do nível 1 e o resto neutro. Os melhores fits reais de um júnior ficam entre 45 e 55; o 70 da primeira versão só era alcançado com o stack quase perfeito.

---

## 9. Prontidão por vaga

### 9.1 Pesos do loop por família (padrão inicial)

| Família | Live coding | System design | Code review / case | Screenings | Inglês |
|---|---|---|---|---|---|
| platform / infra | 0.25 | 0.35 | 0.10 | 0.15 | 0.15 |
| backend | 0.35 | 0.25 | 0.10 | 0.15 | 0.15 |
| frontend | 0.35 | 0.15 | 0.20 | 0.15 | 0.15 |
| data | 0.30 | 0.25 | 0.15 | 0.15 | 0.15 |
| web3 infra | 0.30 | 0.30 | 0.10 | 0.15 | 0.15 |
| estágio / júnior | 0.45 | 0.10 | 0.10 | 0.20 | 0.15 |

Ajuste por empresa: se você registrar no pipeline o que foi cobrado em entrevistas daquela empresa (ou se a vaga citar "take-home", "pair programming", "system design"), os pesos da empresa sobrescrevem os da família.

### 9.2 Fórmula

```
prontidão = round(100 · Σ(peso_trilha(família) · progresso_trilha))
maior_lacuna = argmax(peso_trilha · (1 − progresso_trilha))
```

---

## 10. Trilhas de preparação

Cada trilha tem itens fixos e uma regra de evidência. O progresso cai quando revisões espaçadas ficam atrasadas (cada item atrasado conta 50% até ser revisado).

| Trilha | Etapa | Itens | Evidência que conta | Recursos |
|---|---|---|---|---|
| **Posicionamento** | Preparar | CV internacional, LinkedIn em inglês, headline, 3 templates de cover letter, portfólio/GitHub | Checklist com link do artefato | — |
| **Histórias STAR** | Preparar | 8 histórias: projeto de impacto, conflito, falha, liderança, prazo, ambiguidade, aprendizado rápido, ownership | Texto escrito + resposta gravada em inglês ≤ 2 min | — |
| **Inglês** | Preparar / Entrevistar | Sessão diária de 15 min | Gravação do dia (streak) + autoavaliação 1–5 | Gravador local, parceiros de conversa |
| **Live coding** | Entrevistar | NeetCode 150 (ou Grind 75), agrupados por padrão | Resolvido dentro do tempo-alvo (Easy 15 / Medium 30 / Hard 45 min) + revisões em 1, 3, 7, 14, 30 dias | [NeetCode](https://neetcode.io), [LeetCode](https://leetcode.com) |
| **System design** | Entrevistar | ~15 problemas clássicos (encurtador de URL, rate limiter, feed, chat, fila de jobs, cache distribuído, notificações…) | Design escrito em 45 min + rubrica própria (requisitos, API, dados, escala, trade-offs) ≥ 3/5 | [Hello Interview](https://www.hellointerview.com), [ByteByteGo](https://bytebytego.com), *Designing Data-Intensive Applications* |
| **Code review / case study** | Entrevistar | 10 revisões de PRs reais de projetos open source + 2 take-homes | Comentários escritos + comparação com a revisão real dos mantenedores | Repositórios open source da sua stack |
| **Screenings** | Entrevistar | Banco de perguntas de recruiter e hiring manager (pitch de 1 min, motivação, salário, disponibilidade) | Resposta gravada com timer + rubrica | [interviewing.io](https://interviewing.io) para mocks com pessoas |
| **Negociação** | Fechar | Faixa-alvo, contraproposta, benefícios, moeda e forma de pagamento | Script escrito com números das faixas coletadas | Dados do próprio cockpit |

### Sincronização com plataformas externas

- **LeetCode:** não há API oficial. Opção 1: marcar manualmente. Opção 2: a GraphQL não oficial do perfil público (pode quebrar; tratar como best-effort).
- **NeetCode 150:** lista fixa versionada no repositório (`tracks/neetcode150.yaml`).
- Demais plataformas: link + registro manual de evidência.

---

## 11. Regras de normalização e elegibilidade

### 11.1 Elegibilidade a partir do Brasil

Aplicadas em ordem, sobre o campo de localização e, depois, a descrição:

| Resultado | Padrões (case-insensitive) |
|---|---|
| `yes` | `brazil`, `brasil`, `latam`, `latin america`, `south america`, `americas`, `worldwide`, `anywhere`, `global`, `remote - any`, `UTC-3`, `GMT-3`, `BRT` |
| `no` | `us only`, `usa only`, `remote (us)`, `us-based`, `must be located in the us`, `authorized to work in the (us\|united states)`, `us citizens`, `security clearance`, `eu only`, `uk only`, `canada only` |
| `unknown` | só `remote`, sem região |

Regra de desempate: um padrão `no` explícito na descrição vence um `remote` genérico; um `yes` explícito (ex.: "we hire in LATAM") vence um `no` vindo só de `location: United States` com `remote: true`.

### 11.2 Senioridade

| Nível | Padrões no título |
|---|---|
| intern | `intern`, `internship`, `estágio`, `estagiário` |
| junior | `junior`, `jr`, `entry`, `new grad`, `associate`, `I` (algarismo romano no fim) |
| mid | `mid`, `pleno`, `II` |
| senior | `senior`, `sr`, `sênior`, `III` |
| staff+ | `staff`, `principal`, `lead`, `architect`, `head` |

### 11.3 Contrato e moeda

| Campo | Padrões |
|---|---|
| contractor | `contractor`, `independent contractor`, `1099`, `B2B` |
| eor | `deel`, `oyster`, `remote.com`, `rippling`, `papaya` |
| pj | `PJ`, `pessoa jurídica` |
| clt | `CLT` |
| USD | `$`, `USD`, `US$` + contexto sem `R$` |
| BRL | `R$`, `BRL` |
| EUR | `€`, `EUR` |

Salário: regex para `\d+[kK]?` com faixa (`–`, `-`, `to`, `a`) e período (`/yr`, `/year`, `/month`, `/mês`, `/hr`). Converte para USD/ano com câmbio diário fixo do dia da coleta.

### 11.4 Skills

- Dicionário `skills.yaml`: `canonical → [sinônimos]` (ex.: `kubernetes: [k8s, kube]`, `postgresql: [postgres, psql]`, `golang: [go]` com regra de contexto para evitar falso positivo com o verbo "go").
- Busca com bordas de palavra.
- Required vs. nice-to-have por seções (`requirements`, `what you'll need`, `must have` vs. `nice to have`, `bonus`, `plus`).

### 11.5 Família do cargo

Por palavras no título, com prioridade: `platform`, `infrastructure|infra|sre|devops|reliability` → infra, `developer tools|devtools|dx` → devtools, `data engineer|analytics engineer` → data, `frontend|front-end` → frontend, `backend|back-end` → backend, `blockchain|web3|smart contract|protocol` → web3, `ios|android|mobile` → mobile.

---

## 12. Camada de IA opcional

Regra: a IA **só adiciona campos com prefixo `ai_` e sugestões**. O score determinístico continua sendo o principal, e o app funciona inteiro com a IA desligada.

| Uso | Entrada | Saída | Por que vale |
|---|---|---|---|
| Parse de HN fora do padrão | Comentário bruto | `ai_company`, `ai_role`, `ai_location` | ~10–20% dos posts fogem do cabeçalho |
| Skills implícitas | Descrição | `ai_skills_suggested` | Pega skills fora do dicionário. Você aprova antes de entrarem no dicionário. |
| Match semântico | Perfil + vaga | `ai_fit_note` (texto) | Segunda opinião, não altera o `fit` |
| Cover letter | Template + vaga | Rascunho revisado | Melhora a redação do template |
| Feedback de mock | Transcrição da gravação | Comentários por item da rubrica | Complementa a autoavaliação |

Configuração: `ai.enabled: false` por padrão, com provedor e chave no `config.yaml`. Custos e chamadas registrados em log.

---

## 13. Arquitetura técnica

### 13.1 Componentes

```mermaid
flowchart LR
    subgraph Workers
        SCH["Scheduler<br/>cron"] --> COL["Collectors<br/>um por fonte"]
        COL --> NRM["Normalizer<br/>regras + dicionários"]
        NRM --> SCR["Scorer<br/>fit + prontidão"]
    end
    SCR --> DB[("PostgreSQL<br/>ou SQLite local")]
    DB --> API["API HTTP"]
    API --> UI["Web UI<br/>feed · vaga · trilhas · pipeline"]
    API --> NTF["Notificações<br/>e-mail · Telegram"]
    CFG["profile.yaml<br/>config.yaml<br/>skills.yaml"] --> NRM
    CFG --> SCR
    AI["Camada de IA<br/>opcional"] -.-> NRM
    AI -.-> UI
```

### 13.2 Stack sugerida

| Camada | Opção | Por quê |
|---|---|---|
| Workers e API | Go ou Python | Coletores são HTTP + JSON. Go dá binário único; Python tem ecossistema de parsing. |
| Banco | SQLite (local) → PostgreSQL (servidor) | Começa simples; full-text search do Postgres ajuda no matching. |
| Agendamento | cron / systemd timers / GitHub Actions | Sem infraestrutura extra no início. |
| UI | Server-rendered (HTMX) ou React leve | Feed, detalhe da vaga, trilhas e pipeline. |
| Autofill (fase 4) | Playwright | Formulários de ATS. |
| Notificação | E-mail ou bot do Telegram | Resumo diário de vagas novas elegíveis. |

### 13.3 Estrutura de repositório

```
startup-jobs-cockpit/
├── cmd/                  # binários: collector, api, cli
├── collectors/           # greenhouse, lever, ashby, himalayas, hn, yc, gupy, github...
├── normalize/            # eligibility, seniority, contract, salary, skills, family
├── score/                # fit, readiness, breakdown
├── tracks/               # neetcode150.yaml, system_design.yaml, star.yaml...
├── dictionaries/         # skills.yaml, locations.yaml, families.yaml
├── web/                  # UI
├── config/               # config.example.yaml, profile.example.yaml
├── testdata/             # vagas reais anonimizadas para testes de regra
└── docs/                 # este documento
```

### 13.4 Testabilidade

Por ser determinístico, cada regra tem teste de tabela: `(texto de entrada) → (campo esperado)`. O `testdata/` guarda vagas reais de cada fonte. Uma mudança de regra que quebra a classificação aparece no CI.

---

## 14. Roadmap

| Fase | Escopo | Critério de pronto |
|---|---|---|
| **0 · Fundação** | `profile.yaml`, dicionários, modelo de dados, CLI | `cockpit score job.json` retorna fit + detalhamento |
| **1 · MVP de coleta** | Greenhouse, Lever, Ashby, Himalayas, HN; normalização; filtros duros; fit | Resumo diário com vagas elegíveis ordenadas por fit |
| **2 · Descoberta** | YC (yc-oss), boards de VC, detecção de ATS, Gupy, repositórios GitHub, RemoteOK, WWR | ≥ 500 empresas monitoradas |
| **3 · Preparação** | Trilhas, evidências, revisão espaçada, prontidão por vaga, matriz fit × prontidão | Cada vaga mostra prontidão e maior lacuna |
| **4 · Pipeline e fechamento** | Estados, follow-ups, faixas salariais, checklist de contrato, templates de cover letter | Pipeline completo da vaga salva à oferta |
| **5 · Aplicação assistida** | Autofill Playwright para Greenhouse/Lever/Ashby, sempre com confirmação | Formulário padrão preenchido em < 1 min |
| **6 · IA opcional** | Parse de HN, skills sugeridas, notas de fit, feedback de mock | Tudo desligável sem perda de função |

---

## 15. Riscos, limites e compliance

| Risco | Mitigação |
|---|---|
| Termos de uso e scraping | Prioridade para APIs oficiais; respeitar robots.txt e rate limits; sem LinkedIn/Wellfound; sem redistribuição de vagas de Himalayas/Remotive; atribuição para RemoteOK/WWR. |
| APIs mudam ou quebram | Coletores isolados por fonte, testes com `testdata/`, alerta quando uma fonte retorna 0 vagas. |
| Elegibilidade errada | Mostrar a evidência (`eligibility_evidence`) e o selo "verificar local" em `unknown`. |
| Score enganoso | Detalhamento sempre visível; pesos configuráveis; nunca esconder vagas `unknown`. |
| Salário incompleto | A maioria das vagas não informa: remuneração vale só 10% e "não informado" vira 0.5 neutro. |
| LeetCode sem API oficial | Registro manual como padrão; sincronização como best-effort. |
| Autofill enviando algo errado | Nunca enviar sem confirmação; só campos padrão. |
| Dados pessoais | Local-first; CV e perfil fora de serviços de terceiros, a menos que a IA esteja ligada. |
| Conselho jurídico/fiscal | Fora do escopo: o app indica profissionais. |

---

## 16. Métricas de sucesso

**Do produto (para você)**
- Taxa de resposta: respostas humanas ÷ aplicações (meta: subir mês a mês).
- Taxa de conversão por etapa do pipeline.
- Tempo médio entre a vaga aparecer e você aplicar (vagas costumam fechar em ~2 semanas).
- Prontidão média das vagas aplicadas.

**Do sistema**
- Vagas novas elegíveis por semana.
- % de vagas com `brazil_eligible = unknown` (meta: cair com regras melhores).
- Precisão da elegibilidade em amostra revisada à mão (meta: ≥ 95%).
- Fontes saudáveis ÷ fontes configuradas.

---

## 17. Glossário

| Termo | Significado |
|---|---|
| **ATS** | Applicant Tracking System: sistema onde a empresa publica vagas e recebe candidaturas (Greenhouse, Lever, Ashby, Gupy). |
| **EOR** | Employer of Record: empresa que contrata em nome de outra no seu país (Deel, Oyster, Remote.com). |
| **Contractor / PJ** | Prestação de serviço como pessoa jurídica, sem vínculo CLT. |
| **Fit** | Score 0–100 de quanto a vaga combina com seu perfil e metas. |
| **Prontidão** | Score 0–100 de quão preparado você está para o processo daquela vaga. |
| **Loop** | Conjunto de entrevistas de um processo (screening, live coding, system design...). |
| **STAR** | Situation, Task, Action, Result: formato de resposta para perguntas comportamentais. |
| **Revisão espaçada** | Revisar um item em intervalos crescentes para fixar. |

---

*Referência de estrutura de preparação: etapas públicas do programa Dev na Gringa (Coders): Preparar, Buscar vagas, Entrevistar, Fechar; tipos de entrevista: recruiter screening, hiring manager screening, live coding, code review, system design, case study. Nenhum material do programa é reproduzido aqui.*
