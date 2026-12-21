<?php declare(strict_types=1);
/**
 * ownCloud
 *
 * @author Nabin Magar <nabin@jankaritech.com>
 * @copyright Copyright (c) 2025 Nabin Magar nabin@jankaritech.com
 *
 * This code is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License,
 * as published by the Free Software Foundation;
 * either version 3 of the License, or any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program. If not, see <http://www.gnu.org/licenses/>
 *
 */

namespace TestHelpers;

use GuzzleHttp\Client as GuzzleClient;
use GuzzleHttp\ClientInterface;
use GuzzleHttp\Exception\ClientException;
use GuzzleHttp\Exception\GuzzleException;
use GuzzleHttp\Psr7\Uri;
use GuzzleHttp\Psr7\UriResolver;
use Psr\Http\Message\ResponseInterface;
use Symfony\Component\HttpFoundation\Response as HttpResponse;
use RuntimeException;

/**
 * A TUS client built directly on Guzzle.
 */

class TusClient {
	public const TUS_VERSION = '1.0.0';

	private ?ClientInterface $client = null;

	/**
	 * @var array
	 */
	private array $clientOptions;

	private int $fileSize = 0;
	private string $filePath = '';
	private string $checksumAlgorithm = 'sha256';
	private bool $partial = false;
	private int $partialOffset = -1;
	private string $apiPath = '/files';
	private string $key = '';
	private string $fileName = '';
	private string $checksum = '';

	/**
	 * @var array
	 */
	private array $metadata = [];

	/**
	 * @var array|string[]
	 */
	protected array $headers = ['Tus-Resumable' => self::TUS_VERSION];

	/**
	 * @var array
	 */
	private array $locations = [];

	/**
	 * @param string $baseUri
	 * @param array $clientOptions
	 */
	public function __construct(string $baseUri, array $clientOptions = []) {
		$this->clientOptions = ['base_uri' => $baseUri] + $clientOptions;
	}

	/**
	 * Builds the Upload-Checksum header value: "<algorithm> <base64 or raw digest>"
	 *
	 * @return string
	 */
	private function getUploadChecksumHeader(): string {
		if ($this->checksum !== '') {
			return $this->checksumAlgorithm . ' ' . base64_encode($this->checksum);
		}
		$hash = hash_file($this->checksumAlgorithm, $this->filePath, true);
		if ($hash === false) {
			throw new RuntimeException("Cannot checksum file: $this->filePath");
		}
		return $this->checksumAlgorithm . ' ' . base64_encode($hash);
	}

	/**
	 * Builds the Upload-Metadata header value: comma-separated "key base64(value) pairs"
	 *
	 * @return string
	 */
	private function getUploadMetadataHeader(): string {
		$pairs = [];
		foreach ($this->metadata as $key => $value) {
			$pairs[] = $value === '' ? $key : $key . ' ' . base64_encode($value);
		}
		return implode(',', $pairs);
	}

	/**
	 * Reads up to $bytes bytes of the local file starting at $offset
	 *
	 * @param int $offset
	 * @param int $bytes
	 *
	 * @return string
	 */
	private function getData(int $offset, int $bytes): string {
		if ($this->filePath === '') {
			throw new RuntimeException("No file set; call file() first");
		}
		$handle = fopen($this->filePath, 'rb');
		if ($handle === false) {
			throw new RuntimeException("Cannot open file: $this->filePath");
		}
		try {
			if ($offset > 0 && fseek($handle, $offset) !== 0) {
				throw new RuntimeException("Cannot seek to offset $offset");
			}
			$data = $bytes > 0 ? fread($handle, $bytes) : '';
			if ($data === false) {
				throw new RuntimeException("Failed reading file data");
			}
			return $data;
		} finally {
			fclose($handle);
		}
	}

	/**
	 * Resolves a location header against the base URI
	 *
	 * @param string $location
	 *
	 * @return string
	 */
	private function resolveLocation(string $location): string {
		$base = $this->clientOptions['base_uri'] ?? '';
		return (string) UriResolver::resolve(new Uri((string) $base), new Uri($location));
	}

	/**
	 * @return bool
	 */
	public function isPartial(): bool {
		return $this->partial;
	}

	/**
	 * Returns the Guzzle client
	 *
	 * @return ClientInterface
	 */
	public function getClient(): ClientInterface {
		return $this->client ??= new GuzzleClient($this->clientOptions);
	}

	/**
	 * @return int
	 */
	public function getFileSize(): int {
		return $this->fileSize;
	}

	/**
	 * Returns the upload location stored for the current key.
	 *
	 * @return string
	 */
	public function getUrl(): string {
		$location = $this->locations[$this->key] ?? null;
		if ($location === null) {
			throw new RuntimeException("No upload URL known for key '$this->key'");
		}
		return $location;
	}

	/**
	 * @return string
	 */
	public function getKey(): string {
		return $this->key;
	}

	/**
	 * @param string $key
	 *
	 * @return $this
	 */
	public function setKey(string $key): static {
		$this->key = $key;
		return $this;
	}

	/**
	 * @param string $path
	 *
	 * @return $this
	 */
	public function setApiPath(string $path): static {
		$this->apiPath = $path;
		return $this;
	}

	/**
	 * @param array $metadata
	 *
	 * @return $this
	 */
	public function setMetadata(array $metadata): static {
		$this->metadata = $metadata;
		return $this;
	}

	/**
	 * @param string $algorithm
	 *
	 * @return $this
	 */
	public function setChecksumAlgorithm(string $algorithm): static {
		$this->checksumAlgorithm = $algorithm;
		return $this;
	}

	/**
	 * Overrides the checksum sent in Upload-Checksum, instead of hashing the file.
	 * The vaule is base64-encoded when the header is built.
	 *
	 * @param string $checksum
	 *
	 * @return $this
	 */
	public function setChecksum(string $checksum): static {
		$this->checksum = $checksum;
		return $this;
	}

	/**
	 * Sets the local file to upload and the name it should get on the server.
	 * Also, records the file name in the upload metadata.
	 *
	 * @param string $file
	 * @param string|null $name
	 *
	 * @return $this
	 */
	public function file(string $file, ?string $name = null): static {
		$size = @filesize($file);
		if ($size === false) {
			throw new RuntimeException("Cannot read file: $file");
		}
		$this->filePath = $file;
		$this->fileName = $name ?? basename($file);
		$this->fileSize = $size;
		if ($this->fileName !== '') {
			$this->metadata['filename'] = $this->fileName;
		}
		return $this;
	}

	/**
	 * creates a resource with a post request and returns response.
	 *
	 * @param string $key
	 * @param int $bytes
	 *
	 * @return ResponseInterface
	 * @throws GuzzleException
	 */
	public function createWithUploadRR(string $key, int $bytes = -1): ResponseInterface {
		$bytes = $bytes < 0 ? $this->fileSize : $bytes;
		$headers = $this->headers + [
			'Upload-Length' => $this->fileSize,
			'Upload-Key' => $key,
			'Upload-Checksum' => $this->getUploadChecksumHeader(),
			'Upload-Metadata' => $this->getUploadMetadataHeader(),
		];
		$data = '';
		if ($bytes > 0) {
			$data = $this->getData(0, $bytes);

			$headers += [
				'Content-Type' => 'application/offset+octet-stream',
				'Content-Length' => \strlen($data),
			];
		}
		if ($this->isPartial()) {
			$headers += ['Upload-Concat' => 'partial'];
		}
		try {
			$response = $this->getClient()->request(
				'POST',
				$this->apiPath,
				[
					'body' => $data,
					'headers' => $headers,
				],
			);
		} catch (ClientException $e) {
			$response = $e->getResponse();
		}
		if ($response->getStatusCode() === HttpResponse::HTTP_CREATED && $response->hasHeader('Location')) {
			$this->locations[$key] = $this->resolveLocation($response->getHeaderLine('Location'));
			if ($key !== $this->key) {
				$this->locations[$this->key] = $this->locations[$key];
			}
		}
		return $response;
	}

	/**
	 * upload file and returns response.
	 *
	 * @param int $bytes
	 *
	 * @return ResponseInterface
	 * @throws GuzzleException
	 */
	public function uploadRR(int $bytes = -1): ResponseInterface {
		$bytes = $bytes < 0 ? $this->getFileSize() : $bytes;
		$offset = max($this->partialOffset, 0);

		$existing = $this->sendHeadRequest();
		if ($existing !== null) {
			$offset = $existing;
		} else {
			// Create a new upload
			$response = $this->createWithUploadRR($this->getKey(), 0);
			if ($response->getStatusCode() !== HttpResponse::HTTP_CREATED) {
				return $response;
			}
		}

		$data = $this->getData($offset, $bytes);
		$headers = $this->headers + [
			'Content-Type' => 'application/offset+octet-stream',
			'Content-Length' => \strlen($data),
			'Upload-Checksum' => $this->getUploadChecksumHeader(),
		];
		if ($this->isPartial()) {
			$headers += ['Upload-Concat' => 'partial'];
		} else {
			$headers += ['Upload-Offset' => $offset];
		}

		return $this->getClient()->request(
			'PATCH',
			$this->getUrl(),
			[
				'body' => $data,
				'headers' => $headers,
			],
		);
	}

	/**
	 * Asks the server how many bytes it already has (HEAD request).
	 *
	 * @return int|null
	 * @throws GuzzleException
	 */
	public function sendHeadRequest(): ?int {
		if (!isset($this->locations[$this->key])) {
			return null;
		}
		try {
			$response = $this->getClient()->request(
				'HEAD',
				$this->getUrl(),
				[
					'headers' => $this->headers,
				],
			);
		} catch (ClientException) {
			unset($this->locations[$this->key]);
			return null;
		}
		if ($response->getStatusCode() !== HttpResponse::HTTP_OK || !$response->hasHeader('Upload-Offset')) {
			return null;
		}
		return (int) $response->getHeaderLine('Upload-Offset');
	}
}
