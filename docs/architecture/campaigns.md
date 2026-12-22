# Campaigns

Architecture note for INK-44 and ADR 0030.

```
world pack (rome)                      core
  world.json  --capabilities--> conquests?
  campaigns.json  ------------> client loader --> Campaigns tab
                                        |  Launch (prefilled topic)
                                        v
                                 POST /v1/scout/expeditions { ..., campaign_ref }
                                        |
                              ScoutExpeditionCreated (campaign_ref)
                                        |
                          expeditions list  --> theatre status (derived)
```

## `campaigns.json`
`{ "campaigns": [ { id, name{en,pl}, era{en,pl}, summary{en,pl}, theatres: [ { id, name{en,pl}, year,
summary{en,pl}, topic{en,pl}, objective{en,pl} } ] } ] }`. `id` is lowercase kebab-case; `year` is a
signed integer (negative is BC). Four to six theatres per campaign.

## Status
`ref = campaign/theatre`. No expedition with the ref: **open**. One planned or running: **underway**.
One done: **conquered** (wins over underway). Failed or stopped expeditions do not count.

## Boundaries
Core: `campaign_ref` on the expedition. World: the content and the tab. Settings: nothing.
