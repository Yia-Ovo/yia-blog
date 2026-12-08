export interface StaticCdnExportOptions {
  readonly distDir?: string
  readonly appearanceDir?: string
  readonly outDir?: string
}

export interface StaticCdnFile {
  readonly bytes: number
  readonly sha256: string
  readonly kind: 'asset' | 'appearance' | 'control'
}

export interface StaticCdnManifest {
  readonly schema: 1
  readonly fileCount: number
  readonly assetFiles: number
  readonly appearanceFiles: number
  readonly expandedBytes: number
  readonly catalogSha256: string
  readonly files: Readonly<Record<string, StaticCdnFile>>
  readonly platformHeadersVerified: false
  readonly platform404Verified: false
}

/** 复制公开资源原字节到一个新目录；清单作为返回值，不写入上传目录。 */
export function exportStaticCdn(options?: StaticCdnExportOptions): Promise<StaticCdnManifest>
