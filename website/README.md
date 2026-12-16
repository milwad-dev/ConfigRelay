# ConfigRelay website

The landing page uses Astro and Tailwind CSS. All static assets are served under `/ConfigRelay/`.

## Local development

Use Node.js 24 and run these commands from `website/`.

```sh
npm ci
npm run dev
```

Open [the landing page](http://localhost:4321/ConfigRelay/). Run `npm run format` to format the source.

## Testing

```sh
npm run build
npm test
npm run test:browser
```

The browser checks use installed Google Chrome. Set `CHROME_PATH` to use another Chromium executable. They start their own preview server and mock GitHub's API. Run `npm run preview` to inspect the production build manually.

Run `npm run screenshots` to regenerate the walkthrough images from the desktop files with synthetic data. Review the three JPGs in `public/` before committing them. The interactive checker in `Preview.astro` simulates checks locally.

## Deployment

In [Settings → Pages](https://github.com/milwad-dev/ConfigRelay/settings/pages), choose **GitHub Actions** as the source. The [Website workflow](../.github/workflows/website.yml) tests pull requests and deploys changes to `website/` or the workflow on pushes to `main`. To redeploy, run **Actions → Website → Run workflow** on `main`.

The deployment target is [milwad-dev.github.io/ConfigRelay/](https://milwad-dev.github.io/ConfigRelay/). Update `site` and `base` in `astro.config.mjs` and the matching tests when moving the site.

Downloads use GitHub's latest release URLs. Keep the filenames in `src/releases.ts` and the build tests in sync with the release workflow.

## Release statistics

The [release history](https://milwad-dev.github.io/ConfigRelay/#releases) uses the public GitHub API directly from the browser. No token, analytics service or app telemetry is required.

- The repository endpoint supplies stars. GitHub’s latest release endpoint supplies the stable version so the label follows the download links.
- The site reads every page of public releases, including prereleases. It sums ZIP and DMG download counts, excluding checksums. The macOS total includes both `darwin` and `macOS` filenames. Unrecognized packages appear under Other.
- Each history row links to the release notes. The page shows five releases at a time, newest first. Downloads include repeat requests and cannot identify installations.
- If a request fails or GitHub rate-limits the browser, direct download links still work. A failed history request hides incomplete totals.
