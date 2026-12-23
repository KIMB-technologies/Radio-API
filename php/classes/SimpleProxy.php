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
 * Simple PHP based proxy for web requests, here mostly media files.
 * 	This is used if Docker/ NGINX is not available.
 */
class SimpleProxy {
	
	public static $TIMEOUT = 2;
	
	private static function getAllRequestHeaders(){
		// preg_grep on keys
		$headers = [];
		foreach( $_SERVER as $key => $value ){
			if( in_array( $key, ['CONTENT_LENGTH', 'CONTENT_TYPE', 'REQUEST_METHOD']) ||
				null !== $key = preg_filter('/^HTTP_([A-Za-z_]+)$/', '$1', $key )  
			){
				//make CamelCase and replace _ by -, e.g. MY_HEADER to My-Header
				$key = str_replace(' ', '-', ucwords(strtolower(str_replace('_', ' ', $key))));
				$headers[$key] = $value . "";
			}
		}
		return array_diff( $headers, [' ', '']);
	}
	
	private static function createOptionsByHeaders( $headers ){
		// Method
		$method = $headers['Request-Method'];
		if( !in_array( strtolower( $method ), ['head','get','post'] ) ){
			die('Unsupported HTTP Type');
		}
		unset($headers['Request-Method']);
		
		// Host is set when opening the url
		unset($headers['Host']);

		// Other Header fields
		array_walk( $headers, function (&$value, $key) {
				$value = $key . ': ' . preg_replace( "/:|\n|\r/", '', $value );
		});
		
		//POST
		if( strtolower( $method ) == 'post' ){
			$postdata = http_build_query( $_POST );
		}
		else{
			$postdata = null;
		}
		
		// Create
		return array(
			'method' => $method,
			'header' => implode( "\r\n", $headers ) . "\r\n",
			'timeout' => self::$TIMEOUT,
			'content' => $postdata
		);
	}

	private static function sendHeader( $header ){
		foreach( $header as $h ){
			header( preg_replace( "/\n|\r/", '', $h ) );
		}
	}

	public static function open( $url ){
		$result = Helper::openUrl( $url, self::createOptionsByHeaders( self::getAllRequestHeaders() ) );

		if( !is_null($result) ){
			$f = $result['stream'];
			self::sendHeader($result['header']);
			// unset the execution limit (long time proxying)
			set_time_limit(0);
			// while something to proxy and still a client
			while(!feof($f) && !connection_aborted() ){
				echo fread($f, 128);
				flush();
			};
			fpassthru($f);
			fclose($f);
		}
		else{
			die('Connection Error');
		}
	}
}

?>