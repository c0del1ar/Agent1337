import raw from "./testdata/composer_submission.json";

/**
 * One typed view of the shared Composer submission fixture.
 *
 * The same JSON is read by the Go integration test, so the concrete text,
 * byte sizes, truncated flags, the image identity/size and the expected
 * input kinds cannot drift between the real Composer test, the reopened
 * receipt test and the backend contract test.
 */
export type ComposerCaseName =
  | "full_text_on"
  | "excerpt_on"
  | "text_off"
  | "image_on"
  | "image_off";

export interface ComposerSubmissionCase {
  filename: string;
  fileText?: string;
  approvedText?: string;
  fileBytes?: number;
  sizeBytes: number;
  truncated?: boolean;
  expectedKind: "excerpt" | "reference" | "image";
  imageParts?: number;
  mustNotAppear?: string[];
  label?: string;
}

export interface ComposerImage {
  filename: string;
  sizeBytes: number;
  bytesHex: string;
}

export interface ComposerSubmissionFixture {
  maxExcerptBytes: number;
  image: ComposerImage;
  cases: Record<ComposerCaseName, ComposerSubmissionCase>;
}

export const composerFixture = raw as unknown as ComposerSubmissionFixture;
export const composerCases = composerFixture.cases;
export const composerCaseNames: ComposerCaseName[] = [
  "full_text_on", "excerpt_on", "text_off", "image_on", "image_off",
];
