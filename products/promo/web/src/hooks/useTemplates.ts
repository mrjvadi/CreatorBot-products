import { bannerApi, type BannerTemplate, type CampaignTemplate, type Template } from '../bannerApi'
import { useLoad, type Loaded } from '@kit/lib'

export type Named<D> = { id: number; name: string; data: D }

/** The saved templates, split by kind. */
export function useTemplates(): { data: Loaded<{ all: Template[]; banner: Named<BannerTemplate>[]; campaign: Named<CampaignTemplate>[] }>; reload: () => void } {
  const [data, reload] = useLoad(async () => {
    const all = await bannerApi.templates()
    const banner: Named<BannerTemplate>[] = []
    const campaign: Named<CampaignTemplate>[] = []
    for (const x of all) {
      if (x.kind === 'banner') banner.push(x)
      else campaign.push(x)
    }
    return { all, banner, campaign }
  }, [])
  return { data, reload }
}
