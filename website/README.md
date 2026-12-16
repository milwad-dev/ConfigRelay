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

Downloads use GitHub's latest release URLs. Keep the filenames in `src/releases.ts` and the build tests in sync with the release workflow. The browser requests the latest release metadata and star count from GitHub. If those requests fail, the release notes and download links remain available.
