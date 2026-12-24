import java.io.*;
import java.util.*;

public class Main {
	public static void main(String[] args) throws Exception {
        Scanner scn = new Scanner(System.in);
        int t = scn.nextInt();
        while(t-- > 0) {
        	String key = scn.next();
//          char[] arr1 = key.toCharArray();
        	String value = scn.next();
//          char[] arr2 = value.toCharArray();
        	int n = value.length();
        	int[] arr = new int[n];
          
        	if(value.length() < 2) {
        		System.out.println("0");
        	}else {
        		for(int i = 0; i < value.length(); i++) {
        			for(int j = 0; j < key.length(); j++) {
        				if(value.charAt(i) == key.charAt(j)) {
        					arr[i] = j;
        					break;
        				}
        			}
        		}
        		int sum = 0;
        		for(int i = 0; i < arr.length-1; i++) {
        			int ans = Math.abs(arr[i+1] - arr[i]);
        			sum += ans;
        		}
        		System.out.println(sum);
        	}
        }
    }
}