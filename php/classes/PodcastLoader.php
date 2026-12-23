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
 * Loads Podcasts from RSS or Nextcloud links, caches and parses them
 */
class PodcastLoader {

	/**
	 * Redis Cache of Podcasts
	 */
	private static $redis = null;

	/**
	 * Redis Setup
	 */
	private static function loadRedis(){
		if( is_null(self::$redis) ){
			self::$redis = new Cache('podcast_loader');
		}
	}

	/**
	 * Nextcloud share loader
	 */
	private static function loadFromNextcloud( string $url, bool $sort = true ) : array {
		// "<server base path> / <possibly index.php> /s/ <token>"
		if(preg_match('/^(https?\:\/\/.*)(?<!index\.php)(\/index\.php)?\/s\/([0-9A-Za-z]+)/', $url, $matches) !== 1){
			return array('title' => '', 'logo' => '', 'episodes' => array());
		}
		$server = $matches[1]; // the base path to nextcloud
		$useindex = !empty($matches[2]); // used index.php to access files?
		$share = $matches[3]; // the token/ name of share

		// do webdav request
		$data = Helper::fetchUrl( $server . '/public.php/webdav/', array(
			'method' => "PROPFIND",
			'header' => "Authorization: Basic " . base64_encode($share . ':')
		));

		// parse webdav XML
		$data = json_decode(json_encode(
				simplexml_load_string( $data, 'SimpleXMLElement', 0, "d", true)
			), true );
	
		$poddata = array(
			'title' => '',
			'logo' => '',
			'episodes' => array()
		);
		$episodes = array();

		if( !is_array($data) ){
			return $poddata;
		}

		// iterate files
		foreach($data["response"] as $r){

			// get data from xml
			$mime = $r["propstat"]["prop"]["getcontenttype"] ?? '';
			$href = $r["href"] ?? '';

			// get filename
			$filename = urldecode(substr( $href, strrpos( $href, '/' ) + 1 ));
			// get streaming/ web url
			if(Config::LEGACY_NEXTCLOUD){ // old NC share download link (before v31)
				$streamurl = $server . ($useindex ? '/index.php' : '') . '/s/'. $share .'/download?path=%2F&files=' . rawurlencode( $filename );
			}
			else{ // new NC share download link (starting v31)
				$streamurl = $server . '/public.php/dav/files/' . $share . '/' . rawurlencode( $filename );
			}

			// is this an audio file?
			if( str_starts_with($mime, 'audio/') ){
				$episodes[] = array(
					'title' => $filename,
					'desc'  => '',
					'url' => $streamurl
				);
			}
			// it this a logo?
			else if(str_starts_with($mime, 'image/') && str_starts_with($filename, "logo") ){
				$poddata['logo'] = $streamurl;
			}
		}

		if($sort){
			usort($episodes, fn($x, $y) => strnatcasecmp($x['title'], $y['title']));
		}
		// reindex episodes, starts with 1
		$poddata['episodes'] = empty($episodes) ? array() : array_combine(range(1, count($episodes)), $episodes);

		return $poddata;
	}

	/**
	 * Convert a parsed Atom feed to the structure of a parsed RSS feed
	 */
	private static function atomToRss( array $atom ) : array {
		// a single element is not wrapped in a list
		$toList = fn($e) => is_array($e) && array_is_list($e) ? $e : array($e);
		$toText = fn($t) => is_string($t) ? $t : '';

		$items = array();
		foreach( $toList($atom['entry']) as $entry ){
			$enclosures = array();
			foreach( $toList($entry['link'] ?? array()) as $link ){
				if( ($link['@attributes']['rel'] ?? '') === 'enclosure' && !empty($link['@attributes']['href']) ){
					$enclosures[] = array('@attributes' => array(
						'url' => $link['@attributes']['href'],
						'type' => $link['@attributes']['type'] ?? ''
					));
				}
			}
			$items[] = array(
				'title' => $toText($entry['title'] ?? ''),
				'description' => $toText($entry['summary'] ?? $entry['content'] ?? ''),
				'enclosure' => count($enclosures) === 1 ? $enclosures[0] : $enclosures
			);
		}

		return array('channel' => array(
			'title' => $toText($atom['title'] ?? ''),
			'image' => array('url' => $toText($atom['logo'] ?? $atom['icon'] ?? '')),
			'item' => $items
		));
	}

	/**
	 * RSS/ Atom loader
	 */
	private static function loadFromFeed( string $url ) : array{
		$rss = Helper::fetchUrl( $url );
		$data = json_decode(json_encode( simplexml_load_string( $rss, 'SimpleXMLElement', LIBXML_NOCDATA ) ), true );
		if( is_array($data) && isset($data['entry']) ){
			$data = self::atomToRss($data);
		}
				
		$poddata = array(
			'title' => is_array($data) ? ($data['channel']['title'] ?? '') : '',
			'logo' => is_array($data) && isset( $data['channel']['image'] ) ? $data['channel']['image']['url'] : '',
			'episodes' => array()
		);

		if( !is_array($data) ){
			return $poddata;
		}

		$eid = 1;

		if( isset( $data['channel']['item']['enclosure'] ) ){ // one item is like "item" : { ... }, but should be like "item" : [ { ... } ]
			$data['channel']['item'] = array( $data['channel']['item'] );
		}

		foreach( $data['channel']['item'] as $item ){
			if( !empty( $item['enclosure'] ) ){
			
				if( count( $item['enclosure'] ) > 1){
					$url = '';
					foreach( $item['enclosure'] as $en ){
						if( substr( $en['@attributes']['type'], 0, 5) == 'audio' ){
							$url = $en['@attributes']['url'];
							break;
						}
					}
					if( empty($url) ){
						$url = $item['enclosure'][0]['@attributes']['url'];
					}
				}
				else{
					$url = $item['enclosure']['@attributes']['url'];
				}

				$poddata['episodes'][$eid] = array(
					'title' => empty( $item['title'] ) ? 'Unnamed' :  $item['title'],
					'desc'  => empty( $item['description'] ) ? '' :  $item['description'] ,
					'url' => $url 
				);
				$eid++;
			}
		}
		return $poddata;
	}

	/**
	 * Podcast from url loader, using the cache
	 */
	public static function getPodcastByUrl( string $url, bool $nextcloud ) : array {
		self::loadRedis();
		$urlKey = 'url.' . sha1($url);
		if( self::$redis->keyExists($urlKey) ){
			return self::$redis->arrayGet($urlKey);
		}

		$poddata = $nextcloud ? self::loadFromNextcloud( $url ) : self::loadFromFeed( $url );
		self::$redis->arraySet($urlKey, $poddata, Config::CACHE_EXPIRE );
		return $poddata;
	}

	/**
	 * Get informations about one episode
	 */
	public static function getEpisodeData( int $id, int $eid, Data $data ) : array{
		$pod = $data->getById( $id );
		if( $pod['tid'] !== 3 ){
			return array();
		}
		$poddata = self::getPodcastByUrl( $pod['url'], !empty($pod['type']) && $pod['type'] == 'nc' );

		if( isset( $poddata['episodes'][$eid] ) ){
			//ok
			return array(
				'episode' => $poddata['episodes'][$eid],
				'title' => $poddata['title'],
				'logo' =>  $poddata['logo'],
				'finalurl' => !empty($pod['finalurl']),
				'proxy' => !empty($pod['proxy']),
				'type' => !empty($pod['type']) && $pod['type'] == 'nc' ? 'nc' : 'rss'
			);
		} 
		else{
			return array();
		}
	}

	/**
	 * Get the Podcast by its ID
	 */
	public static function getPodcastDataById( int $id, Data $data ) : array {
		$pod = $data->getById( $id );
		if( $pod['tid'] !== 3 ){
			return array();
		}
		return self::getPodcastByUrl( $pod['url'], !empty($pod['type']) && $pod['type'] == 'nc' );
	}

	/**
	 * Get nextcloud url list from nextcloud radio station ID
	 */
	public static function getMusicById( int $id, Data $data ) : array {
		$stat = $data->getById($id);
		if( !empty($stat) && $stat['type'] == 'nc' ){ // is a nextcloud station
			self::loadRedis();

			$m3Key = 'm3u.'.sha1($stat['url']);
			if( self::$redis->keyExists($m3Key) ){
				return json_decode(self::$redis->get($m3Key));
			}
			
			$music = self::getPodcastByUrl( $stat['url'], true )['episodes'];
			$urls = array_values(array_map(fn($i) => $i['url'], $music));
			self::$redis->set( $m3Key, json_encode($urls), Config::CACHE_EXPIRE );
			
			return $urls;
		}
		else{
			return array();
		}
	}
}		
?>