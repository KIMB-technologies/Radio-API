<?php
/** 
 * Radio-API
 * https://github.com/KIMB-technologies/Radio-API
 * 
 * (c) 2019 - 2026 KIMB-technologies 
 * https://github.com/KIMB-technologies/
 * 
 * released under the terms of GNU Public License Version 3
 * https://www.gnu.org/licenses/gpl-3.0.txt
 */
defined('HAMARadio') or die('Invalid Endpoint');

/**
 * Helpful functions
 */
class Helper {
	
	/**
	 * Follow all 30x heades and return final url dest.
	 * @param $link the url to follow its redirects
	 */
	public static function getFinalUrl( string $link ) : string {
		$result = self::openUrl($link, array('method' => 'HEAD', 'timeout' => 10, 'ignore_errors' => true));
		if(is_null($result)){
			return $link;
		}
		fclose($result['stream']);
		return $result['url'];
	}

	/**
	 * Load the content of an url
	 * @param $options http context options
	 */
	public static function fetchUrl( string $url, array $options = array() ) : string|false {
		$result = self::openUrl($url, $options);
		if(is_null($result)){
			return false;
		}
		$content = stream_get_contents($result['stream']);
		fclose($result['stream']);
		return $content;
	}

	/**
	 * Open an url, follows redirects
	 * @param $options http context options
	 * @return array|null the stream, its response headers and the final url
	 */
	public static function openUrl( string $url, array $options = array() ) : ?array {
		$header = $options['header'] ?? '';

		for($i = 0; $i < 10; $i++){
			$target = self::resolveUrl($url);
			if(is_null($target)){
				return null;
			}

			$options['header'] = 'Host: ' . $target['host'] . $target['port'] . "\r\n" . $header;
			if(!is_null($target['auth']) && stripos($header, 'Authorization:') === false){
				$options['header'] = 'Authorization: Basic ' . base64_encode($target['auth']) . "\r\n" . $options['header'];
			}
			$options['follow_location'] = 0;

			$stream = fopen($target['url'], 'rb', false, stream_context_create(array(
				'http' => $options,
				'ssl' => array('peer_name' => $target['host'])
			)));
			if($stream === false){
				return null;
			}

			$response = stream_get_meta_data($stream)['wrapper_data'] ?? array();
			$location = self::getRedirect($response);
			if(is_null($location)){
				return array('stream' => $stream, 'header' => $response, 'url' => $url);
			}

			fclose($stream);
			$url = self::joinUrl($url, $location);
		}
		return null;
	}

	/**
	 * Split an url and look up its host
	 * @return array|null url (using the ip), host, port and auth
	 */
	public static function resolveUrl( string $url ) : ?array {
		$parts = parse_url(str_replace(' ', '%20', trim($url)));
		$scheme = strtolower($parts['scheme'] ?? '');
		if( empty($parts['host']) || !in_array($scheme, ['http', 'https'], true) ){
			return null;
		}

		$ip = gethostbyname($parts['host']);
		if( !self::checkIp($ip) ){
			return null;
		}

		$port = isset($parts['port']) ? ':' . $parts['port'] : '';
		return array(
			'url' => $scheme . '://' . $ip . $port . ($parts['path'] ?? '/') . (isset($parts['query']) ? '?' . $parts['query'] : ''),
			'host' => $parts['host'],
			'port' => $port,
			'auth' => isset($parts['user']) ? rawurldecode($parts['user']) . ':' . rawurldecode($parts['pass'] ?? '') : null
		);
	}

	const LOCAL_RANGES = array(
		'0.0.0.0' => 8,
		'10.0.0.0' => 8,
		'100.64.0.0' => 10,
		'127.0.0.0' => 8,
		'169.254.0.0' => 16,
		'172.16.0.0' => 12,
		'192.0.0.0' => 24,
		'192.168.0.0' => 16,
		'198.18.0.0' => 15,
		'224.0.0.0' => 3
	);

	private static function checkIp( string $ip ) : bool {
		if( filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4) === false ){
			return false;
		}
		if( Config::PROXY_LOCAL_RANGE ){
			return true;
		}

		foreach( self::LOCAL_RANGES as $range => $bits ){
			if( (ip2long($ip) >> (32 - $bits)) === (ip2long($range) >> (32 - $bits)) ){
				return false;
			}
		}
		return true;
	}

	private static function getRedirect( array $header ) : ?string {
		$redirect = false;
		$location = null;
		foreach( $header as $h ){
			if( preg_match('/^HTTP\/\S+ (\d+)/i', $h, $matches) === 1 ){
				$redirect = in_array($matches[1], ['301', '302', '303', '307', '308'], true);
			}
			else if( stripos($h, 'Location:') === 0 ){
				$location = trim(substr($h, strlen('Location:')));
			}
		}
		return $redirect && !empty($location) ? $location : null;
	}

	private static function joinUrl( string $base, string $location ) : string {
		if( preg_match('/^[a-z][a-z0-9+.\-]*:/i', $location) === 1 ){
			return $location;
		}
		preg_match('/^([^:]+:)(\/\/[^\/?#]*)([^?#]*)/', $base, $matches);
		if( str_starts_with($location, '//') ){
			return $matches[1] . $location;
		}
		if( str_starts_with($location, '/') ){
			return $matches[1] . $matches[2] . $location;
		}
		if( str_starts_with($location, '?') ){
			return $matches[1] . $matches[2] . $matches[3] . $location;
		}
		$dir = substr($matches[3], 0, (int)strrpos($matches[3], '/'));
		return $matches[1] . $matches[2] . $dir . '/' . $location;
	}

	public static function checkFilename( $n ) : bool {
		return is_string($n) && preg_match( '/^[A-Za-z0-9]+$/', $n ) === 1;
	}

	public static function checkValue($val, string $preg) : bool {
		return is_string($val) && preg_match( $preg, $val ) === 1;
	}

	const CHARS = '0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXY';
	const HEX = '0123456789abcdef';
	const BASE36 = '0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ';

	public static function randomCode( int $len, string $chars = self::CHARS ) : string {
		$r = '';
		$charAnz = strlen( $chars );
		for($i = 0; $i < $len; $i++){
			$r .= $chars[random_int(0, $charAnz-1)];
		}
		return $r;
	}
}
?>